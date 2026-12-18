package agent

import (
	"strings"
	"testing"
)

// A question longer than one short sentence goes back to the model with
// what to do instead; it never reaches the user.
func TestAskUserWantsShortQuestions(t *testing.T) {
	r := &run{a: &Agent{asks: map[string]*interaction{}}}
	long := strings.Repeat("palavra ", 40)
	_, err := r.askUser(map[string]any{"questions": []any{map[string]any{"id": "fonte", "question": long}}})
	if err == nil || !strings.Contains(err.Error(), "at most 200 characters") || !strings.Contains(err.Error(), "fonte") {
		t.Fatalf("err = %v", err)
	}
	if len(r.a.asks) != 0 {
		t.Error("the long question was put to the user")
	}
}
