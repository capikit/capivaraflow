package api

import (
	"context"
	"net/http"
	"net/http/httptest"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/domain"
)

// ctxInternal marks a request the server makes to its own API (the
// manifests folder): it acts as the given user and never crossed the
// network, so no token or cookie is checked. Only code in this process can
// set a context value; nothing from a client can.
type internalCaller struct {
	user domain.User
	via  string
}

const ctxInternal ctxKey = 100

// InProcess returns a transport that serves requests with this server's own
// router, acting as user; via names the caller in the audit log. Like an API
// key, it cannot reach routes that need a person signed in to the panel.
func (s *Server) InProcess(user domain.User, via string) http.RoundTripper {
	return roundTrip(func(req *http.Request) (*http.Response, error) {
		ctx := context.WithValue(req.Context(), chi.RouteCtxKey, nil)
		ctx = context.WithValue(ctx, ctxInternal, internalCaller{user: user, via: via})
		in := req.Clone(ctx)
		in.RequestURI = req.URL.RequestURI()
		in.RemoteAddr = "127.0.0.1:0"
		in.Header.Del("Authorization")
		rec := httptest.NewRecorder()
		s.router.ServeHTTP(rec, in)
		res := rec.Result()
		res.Request = req
		return res, nil
	})
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func internalFrom(r *http.Request) (internalCaller, bool) {
	c, ok := r.Context().Value(ctxInternal).(internalCaller)
	return c, ok
}
