package llm

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"syscall"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

// ErrNoModel says no model was chosen and none could be picked for the
// user: the provider's list could not be read or holds no chat model.
var ErrNoModel = errors.New("no model chosen for this provider")

// SilentError says a provider accepted a call and then sent nothing for
// too long (a full queue on its side, usually). It is not sent again: the
// next call would wait in the same queue.
type SilentError struct {
	Provider string
	After    time.Duration
}

func (e *SilentError) Error() string {
	return fmt.Sprintf("%s: no answer after %s", e.Provider, e.After.Round(time.Second))
}

// StallError is an answer that started and then sent nothing for After: the
// call is dropped instead of waiting for the whole call's time limit. It may
// be sent again when nothing of it reached the person yet.
type StallError struct {
	Provider string
	After    time.Duration
	Cut      bool // it ended in the middle instead: the connection closed, or the server gave up
}

func (e *StallError) Error() string {
	if e.Cut {
		return fmt.Sprintf("%s: the answer ended in the middle", e.Provider)
	}
	return fmt.Sprintf("%s: the answer stopped coming for %s", e.Provider, e.After.Round(time.Second))
}

// CLIError is a failure of a provider that drives a CLI on the server (not
// installed, not signed in, out of plan), with the Problem it maps to ("" when
// none fits: the message says it all).
type CLIError struct {
	Provider string
	Problem  string
	Msg      string
}

func (e *CLIError) Error() string {
	if e.Provider == "" { // an error passed on with its reason, said as it was
		return e.Msg
	}
	return e.Provider + ": " + e.Msg
}

// Why a call to a provider failed, for the person looking at the screen.
const (
	ProblemAuth       = "auth"       // the key was refused
	ProblemAccess     = "access"     // the key may not use this model or feature
	ProblemQuota      = "quota"      // no credit or plan left
	ProblemModel      = "model"      // the model does not exist there
	ProblemNoModel    = "no_model"   // none chosen
	ProblemRateLimit  = "rate_limit" // too many calls
	ProblemOverloaded = "overloaded" // the provider is busy
	ProblemServer     = "server"     // the provider failed
	ProblemSilent     = "silent"     // accepted, then nothing
	ProblemTooLarge   = "too_large"  // more than the plan takes in one request
	ProblemNetwork    = "network"    // could not reach it
	ProblemRequest    = "request"    // it refused what was sent
)

// Problem names why a call to a provider failed, "" when err is not a
// provider's failure (a tool that broke, a cancelled turn).
func Problem(err error) string {
	if err == nil || errors.Is(err, context.Canceled) {
		return ""
	}
	var se *SilentError
	var st *StallError
	if errors.As(err, &se) || errors.As(err, &st) {
		return ProblemSilent
	}
	if _, large := TooLarge(err); large {
		return ProblemTooLarge
	}
	if errors.Is(err, ErrNoModel) {
		return ProblemNoModel
	}
	var ce *CLIError
	if errors.As(err, &ce) && ce.Problem != "" {
		return ce.Problem
	}
	status := 0
	var he *HTTPError
	var ae *anthropic.Error
	switch {
	case errors.As(err, &he):
		status = he.Status
	case errors.As(err, &ae):
		status = ae.StatusCode
	}
	msg := strings.ToLower(err.Error())
	if he != nil {
		msg = strings.ToLower(he.Body)
	}
	switch {
	case status == 401:
		return ProblemAuth
	case status == 402 || (status == 429 && !perMinute.MatchString(msg) && (strings.Contains(msg, "quota") || strings.Contains(msg, "billing") || strings.Contains(msg, "credit"))):
		return ProblemQuota
	case status == 403:
		return ProblemAccess
	case status == 404:
		return ProblemModel
	case status == 429:
		return ProblemRateLimit
	case status == 503 || status == 529 || strings.Contains(msg, "overloaded"):
		return ProblemOverloaded
	case status >= 500:
		return ProblemServer
	case status >= 400:
		return ProblemRequest
	}
	var ne net.Error
	var dns *net.DNSError
	if errors.As(err, &ne) || errors.As(err, &dns) || errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ECONNRESET) {
		return ProblemNetwork
	}
	return ""
}
