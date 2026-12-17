package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"capivaraflow/internal/auth"
	"capivaraflow/internal/domain"
)

// A page of another site cannot sign a visitor in to someone else's account
// (login CSRF): sign-in and setup read only JSON bodies, and a form post
// (text/plain, urlencoded) or a body without a type is refused.
func TestLoginReadsOnlyJSON(t *testing.T) {
	f := ctlServer(t)
	hash, err := auth.HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	u := &domain.User{Email: "mallory@example.com", Name: "Mallory", PasswordHash: hash}
	if err := f.st.CreateUser(t.Context(), u); err != nil {
		t.Fatal(err)
	}
	h := f.api.Handler()
	body := `{"email":"mallory@example.com","password":"correct horse battery"}`
	post := func(path, ctype string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		if ctype != "" {
			r.Header.Set("Content-Type", ctype)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, ct := range []string{"text/plain", "text/plain;charset=UTF-8", "application/x-www-form-urlencoded", "multipart/form-data; boundary=x", ""} {
		for _, path := range []string{"/api/v1/auth/login", "/api/v1/setup"} {
			w := post(path, ct)
			if w.Code != http.StatusUnsupportedMediaType || len(w.Result().Cookies()) != 0 {
				t.Errorf("%s with %q: %d %s %v", path, ct, w.Code, w.Body, w.Result().Cookies())
			}
		}
	}
	for _, ct := range []string{"application/json", "application/json; charset=utf-8"} {
		if w := post("/api/v1/auth/login", ct); w.Code != http.StatusOK || len(w.Result().Cookies()) == 0 {
			t.Errorf("login with %q: %d %s", ct, w.Code, w.Body)
		}
	}
}
