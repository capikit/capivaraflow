package agent_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/llm"
)

// onlyFake knows one provider, "fake"; any other id is gone.
type onlyFake struct{ scripted }

func (o *onlyFake) Get(ctx context.Context, ws, id string) (llm.Provider, llm.Info, error) {
	if id != "" && id != "fake" {
		return nil, llm.Info{}, fmt.Errorf("%w: %s", llm.ErrProviderNotFound, id)
	}
	return o.scripted.Get(ctx, ws, id)
}

// v0.1.45: a browser remembered the provider of an older install. The turn
// started, failed at once, and its "finished" event could arrive before the
// answer to the send, leaving the panel working forever. Now the send itself
// is refused and nothing is kept.
func TestSendRefusesAProviderThatIsGone(t *testing.T) {
	f := setup(t)
	ag := agent.New(f.st, f.eng, &onlyFake{}, f.bus, f.log)
	_, err := ag.Send(*f.u, *f.wf, f.conv, "hi", agent.Options{Mode: domain.AgentAuto, ProviderID: "gone"})
	var v *domain.ValidationError
	if !errors.As(err, &v) || v.Field != "providerId" {
		t.Fatalf("err = %v, want a validation error on providerId", err)
	}
	msgs, err := f.st.Messages(context.Background(), f.conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 0 {
		t.Fatalf("%d messages kept, want none", len(msgs))
	}
	// The conversation is free: the same text with a provider that exists works.
	if _, err := ag.Send(*f.u, *f.wf, f.conv, "hi", agent.Options{Mode: domain.AgentAuto, ProviderID: "fake"}); err != nil {
		t.Fatal(err)
	}
}
