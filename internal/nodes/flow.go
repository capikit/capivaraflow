package nodes

import (
	"errors"
	"time"

	"capivaraflow/internal/domain"
)

// Flow is what the engine offers steps that steer the run itself: loops,
// answers to the HTTP request that started the run, and pauses that wait for
// a date, a call or a person. A step reaches it with c.(nodes.Flow); the
// engine's context always implements it.
type Flow interface {
	// RunBranch runs the steps connected to one of the step's branch outputs
	// (Descriptor.BranchOutputs) with items as their input, and returns the
	// items the branch's last steps produced.
	RunBranch(port string, items []domain.Item) ([]domain.Item, error)
	// Respond answers the HTTP request (webhook or form) that started the
	// run. It reports false when no request is waiting for an answer (a test
	// run, a schedule, or a response already sent).
	Respond(r HTTPResponse) bool
	// Suspend pauses the step until the pause is answered (Resume), its
	// timeout passes, or the run stops. While paused, the run's time limit
	// does not count down.
	Suspend(w WaitRequest) (WaitAnswer, error)
	// Links are the public addresses of the run's resume and approval pages.
	Links() RunLinks
}

// HTTPResponse is the answer a workflow chooses for its HTTP request.
type HTTPResponse struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    []byte            `json:"-"`
}

// WaitRequest describes a pause.
type WaitRequest struct {
	// Kind is "time" (only the timeout ends it), "webhook" (a call to the
	// run's resume address) or "approval" (a person answers).
	Kind string
	// Timeout ends the pause with ErrWaitTimeout; zero waits until the run
	// stops.
	Timeout time.Duration
	// Info is shown to whoever answers (title, message, button labels).
	Info map[string]any
}

// WaitAnswer is how a pause ended.
type WaitAnswer struct {
	Data map[string]any
}

// RunLinks are the addresses that resume a paused run.
type RunLinks struct {
	Resume   string `json:"resumeUrl"`
	Approval string `json:"approvalUrl"`
}

// ErrWaitTimeout ends a pause whose timeout passed.
var ErrWaitTimeout = errors.New("the wait timed out")

// StopError is a failure a workflow raises on purpose (the Stop with error
// step). Code is optional and is kept apart for error workflows.
type StopError struct {
	Code    string
	Message string
}

func (e *StopError) Error() string {
	if e.Code != "" {
		return e.Message + " (code " + e.Code + ")"
	}
	return e.Message
}
