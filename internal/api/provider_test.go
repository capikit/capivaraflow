package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"capivaraflow/internal/netguard"
)

// A provider is changed without its key being typed again, and saving it tells
// whether its address and key work.
func TestProviderEditedAndTested(t *testing.T) {
	netguard.AllowLoopbackForTests()
	f := ctlServer(t)
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case !strings.HasPrefix(r.URL.Path, "/v1/"):
			http.NotFound(w, r)
		case r.Header.Get("Authorization") != "Bearer right-key":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"message":"Invalid API Key"}}`)
		default:
			_, _ = io.WriteString(w, `{"data":[{"id":"small"},{"id":"large"}]}`)
		}
	}))
	defer service.Close()

	head := map[string]string{"Cookie": sessionCookie + "=" + f.session(t, f.admin.ID), "X-Requested-With": "capivaraflow"}
	base := f.server + "/api/v1/workspaces/" + f.ws + "/providers"
	if code, out := send(t, "POST", base, `{"kind":"openai_compat","name":"Harbor models","apiKey":"right-key"}`, head); code != http.StatusBadRequest || !strings.Contains(out, "baseUrl") {
		t.Fatalf("a kind that needs an address, without one: %d %s", code, out)
	}
	code, out := send(t, "POST", base, `{"kind":"openai_compat","name":" Harbor models ","baseUrl":"`+service.URL+`/v1/","apiKey":"right-key"}`, head)
	if code != http.StatusCreated {
		t.Fatalf("adding it: %d %s", code, out)
	}
	list, err := f.st.ListProviders(t.Context(), f.ws)
	if err != nil || len(list) != 1 || list[0].Name != "Harbor models" {
		t.Fatalf("%+v %v", list, err)
	}
	one := base + "/" + list[0].ID
	models := func(query, want string, status int) {
		t.Helper()
		if code, out := send(t, "GET", one+"/models"+query, "", head); code != status || strings.TrimSpace(out) != want {
			t.Errorf("models%s: %d %s", query, code, out)
		}
	}
	models("", `{"default":"","models":["large","small"]}`, http.StatusOK)
	models("?test=1", `{"default":"","models":["large","small"],"tested":"all"}`, http.StatusOK)

	// The key stays when none is sent, and the change is used at once.
	if code, out := send(t, "PATCH", one, `{"name":"Harbor","baseUrl":"`+service.URL+`/v1","defaultModel":" small "}`, head); code != http.StatusOK {
		t.Fatalf("changing the name and the model: %d %s", code, out)
	}
	models("?test=1", `{"default":"small","models":["large","small"],"tested":"all"}`, http.StatusOK)
	// Another key is tried, and its answer comes in the provider's words.
	if code, out := send(t, "PATCH", one, `{"baseUrl":"`+service.URL+`/v1","apiKey":"another-key"}`, head); code != http.StatusOK {
		t.Fatalf("changing the key: %d %s", code, out)
	}
	models("?test=1", `{"error":{"code":"provider_error","message":"openai_compat: HTTP 401: Invalid API Key","problem":"auth","said":"Invalid API Key"}}`, http.StatusBadGateway)
	// An address without a list is told apart from one that refuses.
	if code, out := send(t, "PATCH", one, `{"baseUrl":"`+service.URL+`/v2"}`, head); code != http.StatusOK {
		t.Fatalf("changing the address: %d %s", code, out)
	}
	if code, out := send(t, "GET", one+"/models?test=1", "", head); code != http.StatusBadGateway || !strings.Contains(out, `"code":"no_model_list"`) {
		t.Errorf("an address without a list: %d %s", code, out)
	}
	if code, out := send(t, "PATCH", one, `{"name":"Harbor"}`, head); code != http.StatusBadRequest || !strings.Contains(out, "baseUrl") {
		t.Errorf("taking away the address it needs: %d %s", code, out)
	}
	// The terminal tells the same, after saving.
	saved := ctlOK(t, "workspace", "provider", "edit", "Harbor", "--base-url", service.URL+"/v1")
	has(t, saved, `Updated provider "Harbor".`)
	if strings.Contains(saved, "It answered") {
		t.Errorf("the key is another one: %s", saved)
	}
	has(t, ctlIn(t, "right-key\n", "workspace", "provider", "edit", "Harbor", "--api-key-file", "-"), "It answered with 2 models.")
	has(t, ctlIn(t, "right-key\n", "workspace", "provider", "create", "openai_compat", "--name", "Second", "--base-url", service.URL+"/v1", "--api-key-file", "-"),
		`Added provider "Second"`, "It answered with 2 models.")
	if code, out := send(t, "PATCH", one, `{"baseUrl":"`+service.URL+`/v2"}`, head); code != http.StatusOK {
		t.Fatalf("%d %s", code, out)
	}
	if list, _ = f.st.ListProviders(t.Context(), f.ws); list[0].Name != "Harbor" || list[0].BaseURL != service.URL+"/v2" {
		t.Errorf("after the refused change: %+v", list[0])
	}
}
