package llm

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"time"
)

// Models splits a model field into the models to try in order: "a, b"
// means "use a; when it is busy, b". One name is a list of one.
func Models(s string) []string {
	var out []string
	for _, m := range strings.Split(s, ",") {
		if m = strings.TrimSpace(m); m != "" {
			out = append(out, m)
		}
	}
	if len(out) == 0 {
		return []string{strings.TrimSpace(s)}
	}
	return out
}

// FirstModel is the model a field names first, for what needs one name
// (context windows, model lists).
func FirstModel(s string) string { return Models(s)[0] }

// Busy tells whether an error says the model could not take the call now
// (overloaded, rate limited, unreachable, silent or not there for this
// account), so another model may.
func Busy(err error) bool {
	var se *SilentError
	if errors.As(err, &se) {
		return true
	}
	if ok, _ := Retryable(err); ok {
		return true
	}
	return Missing(err)
}

// Missing tells whether an error says this model is not there for the
// account (gone, renamed, not offered to it): the provider answered 404.
// Asking again would not help, but another model of the list may answer.
func Missing(err error) bool {
	var he *HTTPError
	return errors.As(err, &he) && he.Status == 404
}

// quickAnswer is how long a hosted model that is not the last of its list
// may take to begin: then the next is asked instead.
var quickAnswer = time.Minute

// StreamModels sends the request to each model of r.Model in turn, moving
// on only while a model cannot take it and has sent nothing yet. A model
// that was busy is asked after the others for a few minutes.
func StreamModels(ctx context.Context, p Provider, r Request, onEvent func(Event)) (*Response, error) {
	models := inOrder(p, Models(r.Model))
	var lastErr error
	for i, m := range models {
		r.Model = m
		last := i == len(models)-1
		resp, started, err := streamOne(ctx, p, r, !last && Hosted(p.Kind()), onEvent)
		if err == nil {
			if resp != nil && resp.Model == "" {
				resp.Model = m
			}
			return resp, nil
		}
		limit, large := TooLarge(err)
		if ctx.Err() == nil {
			switch {
			case large:
				learn(p, m, func(l *lesson) { l.limit, l.until = limit, time.Now().Add(limitFor) })
			case Busy(err) && len(models) > 1:
				learn(p, m, func(l *lesson) { l.rest = time.Now().Add(restFor) })
			}
		}
		if started || last || ctx.Err() != nil || !(large || Busy(err)) {
			return resp, err
		}
		lastErr = err
	}
	return nil, lastErr
}

// streamOne asks one model; quick drops it when it has not begun to answer
// after quickAnswer.
func streamOne(ctx context.Context, p Provider, r Request, quick bool, onEvent func(Event)) (*Response, bool, error) {
	call, cancel := context.WithCancel(ctx)
	defer cancel()
	// 0 waiting, 1 answering, 2 given up on: whichever comes first stays.
	var state atomic.Int32
	if quick {
		t := time.AfterFunc(quickAnswer, func() {
			if state.CompareAndSwap(0, 2) {
				cancel()
			}
		})
		defer t.Stop()
	}
	resp, err := p.Stream(call, r, func(ev Event) {
		if state.CompareAndSwap(0, 1) || state.Load() == 1 {
			onEvent(ev)
		}
	})
	if err != nil && state.Load() == 2 && ctx.Err() == nil {
		err = &SilentError{Provider: p.Kind(), After: quickAnswer}
	}
	return resp, state.Load() == 1, err
}
