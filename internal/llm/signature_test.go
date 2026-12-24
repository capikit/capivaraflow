package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"capivaraflow/internal/nodes"
)

// Google signs a tool call and refuses the next request when the signature
// does not come back; other providers never see it.
func TestToolCallSignatureReturns(t *testing.T) {
	var sent []oaMessage
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []oaMessage `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		sent = body.Messages
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"list","arguments":"{}"},"extra_content":{"google":{"thought_signature":"sig-1"}}},{"index":1,"id":"c2","type":"function","function":{"name":"show","arguments":"{}"}}]}}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	p, err := Build("gemini", srv.URL, "k", "m")
	if err != nil {
		t.Fatal(err)
	}
	ask := Message{Role: "user", Parts: []Part{{Type: "text", Text: "go"}}}
	resp, err := p.Stream(context.Background(), Request{Messages: []Message{ask}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Through storage, as the assistant keeps it.
	b, _ := json.Marshal(resp.Message)
	var kept Message
	if err := json.Unmarshal(b, &kept); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Stream(context.Background(), Request{Messages: []Message{ask, kept}}, nil); err != nil {
		t.Fatal(err)
	}
	calls := sent[1].ToolCalls
	if len(calls) != 2 || calls[0].Extra == nil || calls[0].Extra.Google.ThoughtSignature != "sig-1" || calls[1].Extra != nil {
		t.Fatalf("signature not returned as it came: %+v", calls)
	}

	// Another provider gets none of it.
	b, _ = json.Marshal(toOpenAIMessages("groq", "", []Message{kept}))
	if strings.Contains(string(b), "extra_content") {
		t.Fatalf("a signature went to another provider: %s", b)
	}
	// A call another provider made is marked as unsigned for Google.
	other := Message{Role: "assistant", Parts: []Part{{Type: "tool_call", ID: "x", Name: "list"}, {Type: "tool_call", ID: "y", Name: "show"}}}
	m := toOpenAIMessages("gemini", "", []Message{other})
	if m[0].ToolCalls[0].Extra == nil || m[0].ToolCalls[0].Extra.Google.ThoughtSignature != unsignedCall || m[0].ToolCalls[1].Extra != nil {
		t.Fatalf("unsigned call: %+v", m[0].ToolCalls)
	}

	// The AI agent step keeps it between its own calls too.
	step := ToMessages([]nodes.ChatMessage{{Role: "assistant", ToolCalls: []nodes.ToolCall{{ID: "c1", Name: "list", Signature: "sig-1", Origin: "gemini"}}}})
	if step[0].Parts[0].Signature != "sig-1" || step[0].Parts[0].Origin != "gemini" {
		t.Fatalf("step: %+v", step[0].Parts[0])
	}
}
