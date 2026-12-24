package nodes

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"capivaraflow/internal/domain"
)

// Delivery is one request a service sent to a trigger's public address.
// Body is the raw body, exactly as it arrived: signatures are computed over
// these bytes, before anything parses them.
type Delivery struct {
	Method string
	Query  url.Values
	Header http.Header
	Body   []byte
}

// HookResult is what a trigger made of a delivery.
type HookResult struct {
	// Answer is the text to send back for a subscription handshake (a GET
	// the service makes to check the address); empty for a delivery.
	Answer string
	// Events are the events that passed the trigger's filters, each one an
	// execution's input.
	Events []domain.Item
	// IDs are the events' ids, for deduplication ("" for an event without
	// one, which is never deduplicated). Same length as Events.
	IDs []string
	// Received counts the events before the filters.
	Received int
}

// HookTrigger is a trigger that starts a workflow from a service's
// webhook calls at a public address capivaraflow gives it
// (/hooks/m/<workflow id>). It proves the call came from the service, may
// answer a subscription handshake, and splits one call into events.
type HookTrigger interface {
	Node
	// Hook handles one delivery with the trigger's settings and the values
	// of its connection. Errors wrap ErrHookForbidden (a failed handshake
	// or signature) or ErrHookBadRequest; any other error is the trigger's
	// own fault.
	Hook(ctx context.Context, d Delivery, params, credential map[string]any) (HookResult, error)
}

// News is one thing a PollTrigger found: an event that starts a run (nil for
// something it skips) and what to remember once it is dealt with.
type News struct {
	Event domain.Item
	State map[string]any
}

// PollTrigger is a trigger that asks its service for news every few seconds
// while the workflow is active.
type PollTrigger interface {
	Node
	// Poll makes one check with the trigger's settings, the values of its
	// connection and the state the last check left (nil at the first one,
	// which notes where the news are and returns no event).
	Poll(ctx context.Context, params, credential, state map[string]any) ([]News, error)
}

var (
	// ErrHookForbidden: the caller did not prove it is the service.
	ErrHookForbidden = errors.New("refused")
	// ErrHookBadRequest: the request is not one the trigger takes.
	ErrHookBadRequest = errors.New("the trigger does not take this request")
)
