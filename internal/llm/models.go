package llm

import (
	"context"
	"errors"
	"strings"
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

// StreamModels sends the request to each model of r.Model in turn, moving
// on only while a model is busy and has sent nothing yet.
func StreamModels(ctx context.Context, p Provider, r Request, onEvent func(Event)) (*Response, error) {
	models := Models(r.Model)
	var lastErr error
	for i, m := range models {
		started := false
		r.Model = m
		resp, err := p.Stream(ctx, r, func(ev Event) {
			started = true
			onEvent(ev)
		})
		if err == nil || started || i == len(models)-1 || !Busy(err) || ctx.Err() != nil {
			return resp, err
		}
		lastErr = err
	}
	return nil, lastErr
}
