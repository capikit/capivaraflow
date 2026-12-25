package agent

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"

	"capivaraflow/internal/llm"
	"capivaraflow/internal/rolelink"
)

// stubHost answers every request with fixed values and records them.
type stubHost struct {
	saved, emitted, warned []string
	fail                   error
}

func (h *stubHost) Ctx() context.Context { return context.Background() }
func (h *stubHost) Plan() (plan, error)  { return plan{}, nil }
func (h *stubHost) History() ([]llm.Message, error) {
	return []llm.Message{{Role: "user", Parts: []llm.Part{{Type: "text", Text: "hi"}}}}, h.fail
}
func (h *stubHost) Compact(int, bool) error { return h.fail }
func (h *stubHost) Save(role string, _ []llm.Part, _, _ string, _ llm.Usage) error {
	h.saved = append(h.saved, role)
	return h.fail
}
func (h *stubHost) Left() (owed, error)                 { return owed{Ask: "one more page"}, h.fail }
func (h *stubHost) Emit(event string, _ map[string]any) { h.emitted = append(h.emitted, event) }
func (h *stubHost) Call(c llm.Part, cutOff bool) llm.Part {
	return llm.Part{Type: "tool_result", ID: c.ID, Content: "ran " + c.Name}
}
func (h *stubHost) Warn(msg string, _ ...any) { h.warned = append(h.warned, msg) }

// Each request of the assistant process reaches the host; an error comes
// back as text, and an unknown or broken request is refused.
func TestServerAnswersTheAssistantsRequests(t *testing.T) {
	s := NewAssistants(slog.New(slog.NewTextHandler(io.Discard, nil)))
	h := &stubHost{}
	if f := s.answer(h, frame{Op: "history", ID: 1}); f.Err != "" || !strings.Contains(string(f.Body), `"hi"`) || f.ID != 1 || f.Op != "reply" {
		t.Fatalf("history: %+v", f)
	}
	s.answer(h, frame{Op: "save", Body: body(wireSave{Role: "assistant"})})
	s.answer(h, frame{Op: "emit", Body: body(wireEmit{Event: "agent.delta"})})
	s.answer(h, frame{Op: "warn", Body: body(wireEmit{Event: "careful"})})
	if f := s.answer(h, frame{Op: "compact", Body: body(wireCompact{Fixed: 10})}); f.Err != "" {
		t.Fatalf("compact: %+v", f)
	}
	if f := s.answer(h, frame{Op: "call", Body: body(wireCall{Call: llm.Part{ID: "c1", Name: "list"}})}); !strings.Contains(string(f.Body), "ran list") {
		t.Fatalf("call: %s", f.Body)
	}
	if strings.Join(h.saved, ",") != "assistant" || strings.Join(h.emitted, ",") != "agent.delta" || strings.Join(h.warned, ",") != "careful" {
		t.Fatalf("host saw: %v %v %v", h.saved, h.emitted, h.warned)
	}
	if f := s.answer(h, frame{Op: "left"}); string(f.Body) != `{"ask":"one more page"}` {
		t.Fatalf("left: %+v", f)
	}
	h.fail = errors.New("database is closed")
	for _, op := range []string{"history", "compact", "save", "left"} {
		if f := s.answer(h, frame{Op: op, Body: []byte(`{}`)}); f.Err != "database is closed" {
			t.Errorf("%s with a failing host: %+v", op, f)
		}
	}
	for _, op := range []string{"compact", "save", "emit", "call"} {
		if f := s.answer(h, frame{Op: op, Body: []byte(`not json`)}); f.Err == "" {
			t.Errorf("%s with a broken body was accepted", op)
		}
	}
	if f := s.answer(h, frame{Op: "format-disk"}); !strings.Contains(f.Err, "unknown request") {
		t.Fatalf("an unknown request: %+v", f)
	}
}

// What ends a turn in the assistant process means the same in the server.
func TestDoneCarriesTheReason(t *testing.T) {
	if err := (wireDone{}).err(); err != nil {
		t.Fatal(err)
	}
	if err := (wireDone{Canceled: true, Error: "x"}).err(); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := (wireDone{Error: "quota", Problem: llm.ProblemRateLimit}).err(); llm.Problem(err) != llm.ProblemRateLimit {
		t.Fatalf("problem: %v", err)
	}
	if err := (wireDone{Error: "a tool broke"}).err(); err == nil || llm.Problem(err) != "" {
		t.Fatalf("plain error: %v", err)
	}
}

// A line that is not a message ends the link instead of being guessed at.
func TestWireRefusesWhatIsNotAMessage(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	go func() { b.Write([]byte("not json\n")); b.Close() }()
	if _, err := newWire(a).Read(); err == nil {
		t.Fatal("a broken line was read as a message")
	}
}

// An answer too large for the link is told to the assistant process as an
// error of that request, and the link goes on.
func TestSendReplyTooLarge(t *testing.T) {
	a, b := net.Pipe()
	wa, wb := rolelink.NewWire(a), rolelink.NewWire(b)
	defer wa.Close()
	defer wb.Close()
	got := make(chan frame, 2)
	go func() {
		for {
			f, err := wb.Read()
			if err != nil {
				return
			}
			got <- f
		}
	}()
	sendReply(wa, frame{Op: "reply", Turn: "t", ID: 3, Body: body(strings.Repeat("a", rolelink.MaxFrame))})
	if f := <-got; f.ID != 3 || f.Turn != "t" || !strings.Contains(f.Err, "too large") || f.Body != nil {
		t.Fatalf("the reply: %+v", f)
	}
	sendReply(wa, frame{Op: "reply", ID: 4, Body: body("ok")})
	if f := <-got; f.ID != 4 || f.Err != "" {
		t.Fatalf("the next reply: %+v", f)
	}
}

// An error with a known reason reads the same whether the turn ran in the
// server or in the assistant process, and keeps its reason.
func TestWireDoneError(t *testing.T) {
	err := wireDone{Error: "the key was refused", Problem: llm.ProblemAuth}.err()
	if err.Error() != "the key was refused" || llm.Problem(err) != llm.ProblemAuth {
		t.Fatalf("%q %q", err, llm.Problem(err))
	}
	if e := (&llm.CLIError{Provider: "codex", Msg: "x"}).Error(); e != "codex: x" {
		t.Fatal(e)
	}
	if !errors.Is(wireDone{Canceled: true}.err(), context.Canceled) || (wireDone{}).err() != nil || (wireDone{Error: "plain"}).err().Error() != "plain" {
		t.Fatal("the other endings")
	}
}
