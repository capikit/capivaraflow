package store

import (
	"context"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

func TestAgentTurnsKeepTheLastOnesAndGoWithTheConversation(t *testing.T) {
	st := fileStore(t)
	ctx := context.Background()
	var last domain.AgentTurn
	for range keptTurns + 5 {
		last = domain.AgentTurn{WorkspaceID: "w", ConversationID: "c1", UserID: "u"}
		if err := st.StartAgentTurn(ctx, &last); err != nil {
			t.Fatal(err)
		}
		if err := st.EndAgentTurn(ctx, last.ID, domain.TurnDone, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	other := domain.AgentTurn{WorkspaceID: "w", ConversationID: "c2"}
	if err := st.StartAgentTurn(ctx, &other); err != nil {
		t.Fatal(err)
	}
	if err := st.EndAgentTurn(ctx, other.ID, domain.TurnFailed, strings.Repeat("x", maxTurnError+100), "quota"); err != nil {
		t.Fatal(err)
	}
	n, err := st.rd.NewSelect().Model((*agentTurnRow)(nil)).Where("conversation_id = ?", "c1").Count(ctx)
	if err != nil || n != keptTurns {
		t.Fatalf("kept %d turns of the conversation, %v; want %d", n, err, keptTurns)
	}
	turns, err := st.AgentTurns(ctx, "c1", 3)
	if err != nil || len(turns) != 3 || turns[0].ID != last.ID {
		t.Fatalf("the newest turns: %+v, %v", turns, err)
	}
	if all, _ := st.AgentTurns(ctx, "c1", 0); len(all) != keptTurns {
		t.Fatalf("no limit gave %d turns", len(all))
	}
	got, _ := st.AgentTurns(ctx, "c2", 1)
	if len(got) != 1 || got[0].Status != domain.TurnFailed || len(got[0].Error) != maxTurnError || got[0].Reason != "quota" || got[0].EndedAt == nil {
		t.Fatalf("the failed turn: %+v", got)
	}
	// Clearing a conversation forgets its turns, and only its own.
	if err := st.ClearConversation(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	if left, _ := st.AgentTurns(ctx, "c1", 0); len(left) != 0 {
		t.Fatalf("%d turns left after the conversation was cleared", len(left))
	}
	if kept, _ := st.AgentTurns(ctx, "c2", 0); len(kept) != 1 {
		t.Fatal("clearing one conversation took another's turns")
	}
	if n, err := st.InterruptAgentTurns(ctx); err != nil || n != 0 {
		t.Fatalf("nothing was running, yet %d turns were interrupted (%v)", n, err)
	}
}
