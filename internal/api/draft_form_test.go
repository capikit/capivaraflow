package api

import (
	"net/http"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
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
