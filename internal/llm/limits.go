package llm

import (
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// What a provider's refusals teach about a model, kept in memory for a
// while: how large a request it takes, and that it is busy now.

const (
	// limitFor is how long a learned request limit is believed (the plan of
	// the account may change).
	limitFor = 30 * time.Minute
	// restFor is how long a busy model goes to the end of its list.
	restFor = 3 * time.Minute
)

type lesson struct {
	limit int // tokens one request may hold (0: unknown)
	until time.Time
	rest  time.Time
}

var (
	lessonsMu sync.Mutex
	lessons   = map[string]lesson{}
)

// account names whose plan answers a call, so what one key learns is not
// applied to another.
func account(p Provider) string {
	if a, ok := p.(interface{ account() string }); ok {
		return a.account()
	}
	return p.Kind()
}

func learn(p Provider, model string, change func(*lesson)) {
	lessonsMu.Lock()
	defer lessonsMu.Unlock()
	now := time.Now()
	for k, l := range lessons {
		if now.After(l.until) && now.After(l.rest) {
			delete(lessons, k)
		}
	}
	key := account(p) + "\n" + model
	l := lessons[key]
	change(&l)
	lessons[key] = l
}

func learned(p Provider, model string) lesson {
	lessonsMu.Lock()
	defer lessonsMu.Unlock()
	l := lessons[account(p)+"\n"+model]
	if time.Now().After(l.until) {
		l.limit = 0
	}
	return l
}

// RequestLimit is the largest request, in tokens, that every model of a
// field was seen to take: 0 when one of them is not known to have a limit.
func RequestLimit(p Provider, field string) int {
	most := 0
	for _, m := range Models(field) {
		l := learned(p, m).limit
		if l == 0 {
			return 0
		}
		most = max(most, l)
	}
	return most
}

// inOrder puts the models that were busy a moment ago, or take only small
// requests, after the others: each step would otherwise wait for them again.
func inOrder(p Provider, models []string) []string {
	if len(models) < 2 {
		return models
	}
	now := time.Now()
	var ready, later []string
	for _, m := range models {
		if l := learned(p, m); l.limit > 0 || now.Before(l.rest) {
			later = append(later, m)
		} else {
			ready = append(ready, m)
		}
	}
	return append(ready, later...)
}

var (
	perMinute  = regexp.MustCompile(`(?i)per[ _-]?min`)
	limitAsked = regexp.MustCompile(`(?i)limit:? (\d+),(?: used:? \d+,)? requested:? (\d+)`)
)

// defaultLimit is assumed when a provider refuses a request as too large
// for the plan without saying how large it may be.
const defaultLimit = 8000

// TooLarge tells whether a provider refused one request for holding more
// tokens than the account's plan takes in a minute, and how many it takes.
// Sending it again never helps; a smaller request, or another model, does.
func TooLarge(err error) (limit int, ok bool) {
	var he *HTTPError
	if !errors.As(err, &he) || (he.Status != 413 && he.Status != 429) || !perMinute.MatchString(he.Body) {
		return 0, false
	}
	if m := limitAsked.FindStringSubmatch(he.Body); m != nil {
		most, _ := strconv.Atoi(m[1])
		asked, _ := strconv.Atoi(m[2])
		if most > 0 && asked > most {
			return most, true
		}
	}
	return defaultLimit, he.Status == 413
}

var (
	accountIDs = regexp.MustCompile("(?i)( (in|for|of) (the )?(organization|account|project|user))? ?[`'\"]?\\b(org|user|proj|acct)[_-][A-Za-z0-9]{8,}[`'\"]?")
	forAccount = regexp.MustCompile(`(?i) for account '[^']*'`)
)

// said is what a provider's error answer says, without the JSON around it
// nor the identifiers of the account it names.
func said(body string) string {
	msg := findMessage([]byte(body), 0)
	if msg == "" {
		msg = strings.TrimSpace(body)
	}
	msg = forAccount.ReplaceAllString(accountIDs.ReplaceAllString(msg, ""), " for this account")
	if r := []rune(msg); len(r) > 400 {
		msg = string(r[:400]) + "…"
	}
	return msg
}

// findMessage looks for the most telling text of an error object. Services
// that pass another's error on (OpenRouter) put that one in metadata.raw.
func findMessage(b []byte, depth int) string {
	if depth > 8 {
		return ""
	}
	var list []json.RawMessage
	if json.Unmarshal(b, &list) == nil {
		if len(list) == 0 {
			return ""
		}
		return findMessage(list[0], depth+1)
	}
	var text string
	if json.Unmarshal(b, &text) == nil {
		if in := findMessage([]byte(text), depth+1); in != "" {
			return in
		}
		return strings.TrimSpace(text)
	}
	var o map[string]json.RawMessage
	if json.Unmarshal(b, &o) != nil {
		return ""
	}
	for _, k := range []string{"metadata", "raw", "error", "message", "detail"} {
		if v, ok := o[k]; ok {
			if m := findMessage(v, depth+1); m != "" {
				return m
			}
		}
	}
	return ""
}
