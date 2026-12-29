package llm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

// HTTPError is a provider's error answer.
type HTTPError struct {
	Provider   string
	Status     int
	RetryAfter time.Duration // what the provider asked to wait; 0 when it did not say
	Body       string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("%s: HTTP %d: %s", e.Provider, e.Status, said(e.Body))
}

// httpError reads a failed answer.
func httpError(provider string, resp *http.Response) *HTTPError {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4000))
	wait := retryAfter(resp.Header)
	if m := retryDelay.FindSubmatch(b); wait == 0 && m != nil { // Google says it in the body
		if s, err := strconv.ParseFloat(string(m[1]), 64); err == nil {
			wait = min(time.Duration(s*float64(time.Second)), 2*time.Minute)
		}
	}
	return &HTTPError{Provider: provider, Status: resp.StatusCode, RetryAfter: wait, Body: string(b)}
}

var retryDelay = regexp.MustCompile(`"retryDelay":\s*"([0-9.]+)s"`)

// retryAfter reads Retry-After (seconds or a date), capped at two minutes.
func retryAfter(h http.Header) time.Duration {
	v := strings.TrimSpace(h.Get("Retry-After"))
	if v == "" {
		v = strings.TrimSpace(h.Get("Retry-After-Ms"))
		if ms, err := strconv.Atoi(v); err == nil && ms > 0 {
			return min(time.Duration(ms)*time.Millisecond, 2*time.Minute)
		}
		return 0
	}
	if s, err := strconv.Atoi(v); err == nil && s > 0 {
		return min(time.Duration(s)*time.Second, 2*time.Minute)
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := time.Until(t); d > 0 {
			return min(d, 2*time.Minute)
		}
	}
	return 0
}

// retryStatus lists answers that may succeed when sent again: rate limits,
// overload and server failures.
func retryStatus(code int) bool {
	switch code {
	case 408, 425, 429, 500, 502, 503, 504, 529:
		return true
	}
	return false
}

// Retryable reports whether a failed call may succeed if sent again, and
// how long the provider asked to wait (0 when it did not say).
func Retryable(err error) (bool, time.Duration) {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false, 0
	}
	var se *SilentError
	if errors.As(err, &se) {
		return false, 0
	}
	var st *StallError
	if errors.As(err, &st) {
		return true, 0
	}
	var he *HTTPError
	if errors.As(err, &he) {
		if _, large := TooLarge(err); large {
			return false, 0
		}
		return retryStatus(he.Status), he.RetryAfter
	}
	var ae *anthropic.Error
	if errors.As(err, &ae) {
		var wait time.Duration
		if ae.Response != nil {
			wait = retryAfter(ae.Response.Header)
		}
		return retryStatus(ae.StatusCode), wait
	}
	// The connection failed or dropped: a local server restarting, a
	// network blip.
	var ne net.Error
	if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, io.ErrUnexpectedEOF) || (errors.As(err, &ne) && ne.Timeout()) {
		return true, 0
	}
	return strings.Contains(strings.ToLower(err.Error()), "overloaded"), 0
}

var overflowText = regexp.MustCompile(`(?i)context[ _-]?(length|window|size)|too long|maximum context|exceeds? .{0,40}(context|tokens)|n_ctx`)

// ContextOverflow reports whether the provider refused the call for being
// longer than the model's context window.
func ContextOverflow(err error) bool {
	if err == nil {
		return false
	}
	if _, large := TooLarge(err); large {
		return false
	}
	status, text := 0, err.Error()
	var he *HTTPError
	var ae *anthropic.Error
	switch {
	case errors.As(err, &he):
		status, text = he.Status, he.Body
	case errors.As(err, &ae):
		status = ae.StatusCode
	default:
		return false
	}
	return (status == 400 || status == 413) && overflowText.MatchString(text)
}

// Backoff is how long to wait before attempt n (1-based) when the provider
// did not say: 2s, 4s, 8s, 16s, then 30s, plus up to a fifth more at random
// so many callers do not come back at once.
func Backoff(n int) time.Duration {
	d := min(2*time.Second<<(n-1), 30*time.Second)
	return d + time.Duration(rand.Int64N(int64(d/5)+1))
}

// limitWait is how long to wait before attempt n (1-based) when a provider
// takes no more requests for now and does not say until when: 10s, 20s, then
// 30s. These limits are counted by the minute, so four attempts outlast one.
func limitWait(n int) time.Duration {
	d := time.Duration(min(n, 3)) * 10 * time.Second
	return d + time.Duration(rand.Int64N(int64(d/5)+1))
}

// Retry calls fn until it succeeds, fails for good, or attempts are spent.
// Before each new attempt it calls onWait (if set) and waits, honouring
// what the provider asked. fn reports whether it already produced output;
// such a call is never repeated, so nothing reaches the user twice.
func Retry[T any](ctx context.Context, attempts int, fn func() (T, bool, error), onWait func(attempt int, wait time.Duration, err error)) (T, error) {
	for n := 1; ; n++ {
		v, started, err := fn()
		ok, asked := Retryable(err)
		if err == nil || !ok || started || n >= attempts {
			return v, err
		}
		wait := asked
		switch {
		case wait > 0:
		case Problem(err) == ProblemRateLimit:
			wait = limitWait(n)
		default:
			wait = Backoff(n)
		}
		if onWait != nil {
			onWait(n, wait, err)
		}
		select {
		case <-ctx.Done():
			return v, ctx.Err()
		case <-time.After(wait):
		}
	}
}
