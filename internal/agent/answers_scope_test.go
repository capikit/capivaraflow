package agent

import (
	"errors"
	"testing"

	"capivaraflow/internal/domain"
)

// What the assistant asks is answered from its own workspace, by whom it is
// for.
func TestAnswersStayInTheirWorkspace(t *testing.T) {
	ch := make(chan Answer, 1)
	a := &Agent{asks: map[string]*interaction{"q": {id: "q", workspaceID: "ws-a", approveBy: "ana", ch: ch}}}
	if err := a.Resolve("ws-b", "q", Answer{UserID: "ana", Admin: true}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("from another workspace: %v", err)
	}
	if err := a.Resolve("ws-a", "q", Answer{UserID: "bia"}); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("by someone else: %v", err)
	}
	if len(ch) != 0 {
		t.Fatal("a refused answer got through")
	}
	if err := a.Resolve("ws-a", "q", Answer{UserID: "ana"}); err != nil || len(ch) != 1 {
		t.Errorf("by the person asked: %v", err)
	}
}
