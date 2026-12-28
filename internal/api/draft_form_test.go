package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
)

// The form of a draft opens for who may edit the workflow.
func TestDraftFormIsForItsBuilders(t *testing.T) {
	f := ctlServer(t)
	if out, err := applyFile(t, formFlow("Quotes", "quotes")); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	viewer := &domain.User{ID: domain.NewID(), Email: "bruno@example.com", Name: "Bruno Reis"}
	if err := f.st.CreateUser(t.Context(), viewer); err != nil {
		t.Fatal(err)
	}
	if err := f.st.UpsertMember(t.Context(), f.ws, viewer.ID, domain.RoleViewer); err != nil {
		t.Fatal(err)
	}
	for who, c := range map[string]struct {
		token string
		want  int
	}{"a visitor": {"", 401}, "a viewer": {f.key(t, viewer.ID, "viewer"), 404}, "an editor": {f.key(t, f.admin.ID, "editor"), 200}} {
		if code, body := send(t, "GET", f.server+"/api/v1/forms/quotes?test=1", "", bearer(c.token)); code != c.want {
			t.Errorf("%s: %d %s, want %d", who, code, body, c.want)
		}
	}
	if code, body := send(t, "GET", f.server+"/api/v1/forms/quotes", "", nil); code != http.StatusNotFound || !strings.Contains(body, "form_not_found") {
		t.Errorf("not published: %d %s", code, body)
	}
}

// Who tests the form of a draft follows the run in the editor, which is told
// that this one is a test; the answers of visitors to what is published are
// not.
func TestAnswersOfADraftAreATest(t *testing.T) {
	f := ctlServer(t)
	if out, err := applyFile(t, formFlow("Quotes", "quotes")); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	wfs, err := f.st.ListWorkflows(t.Context(), f.ws, "")
	if err != nil || len(wfs) != 1 {
		t.Fatalf("%v %d", err, len(wfs))
	}
	at := f.server + "/api/v1/workspaces/" + f.ws + "/workflows/" + wfs[0].ID
	editor := bearer(f.key(t, f.admin.ID, "editor"))
	events, leave := f.api.Bus.Subscribe(eventbus.WorkflowTopic(wfs[0].ID))
	defer leave()
	queued := func() map[string]any {
		t.Helper()
		for {
			select {
			case ev := <-events:
				if ev.Type == "execution.queued" {
					return ev.Data.(map[string]any)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("no run began")
			}
		}
	}
	answer := `{"values":{"who":"Ana Lima"}}`
	if code, body := send(t, "POST", f.server+"/api/v1/forms/quotes?test=1", answer, editor); code != http.StatusOK {
		t.Fatalf("the draft: %d %s", code, body)
	}
	if d := queued(); d["draft"] != true || d["mode"] != domain.ModeForm {
		t.Errorf("the draft: %v", d)
	}
	if code, body := send(t, "POST", at+"/publish", `{}`, editor); code != http.StatusOK {
		t.Fatalf("publishing: %d %s", code, body)
	}
	if code, body := send(t, "POST", f.server+"/api/v1/forms/quotes", answer, nil); code != http.StatusOK {
		t.Fatalf("a visitor: %d %s", code, body)
	}
	if d := queued(); d["draft"] != false {
		t.Errorf("a visitor: %v", d)
	}
}
