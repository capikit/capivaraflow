package llm

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

// How much of a provider its list of models tried.
const (
	TestedAll     = "all"     // the address, and the key when it has one
	TestedAddress = "address" // the list is shown to anybody: the first message tries the key
	TestedNothing = "nothing" // a tool of this server, whose list says nothing of its sign-in
)

// Test asks a provider somebody has just saved for its models, and tells how
// much of it that tried. Some services show their list to anybody, so one with
// a key is asked once more without it.
func Test(ctx context.Context, p Provider) (models []string, tested string, err error) {
	if models, err = p.Models(ctx); err != nil {
		return nil, "", err
	}
	if AccessOf(p.Kind()) == AccessCLI {
		return models, TestedNothing, nil
	}
	if o, ok := p.(*OpenAICompat); ok && o.apiKey != "" {
		if _, err := NewOpenAICompat(o.kind, o.baseURL, "", "").Models(ctx); err == nil {
			return models, TestedAddress, nil
		}
	}
	return models, TestedAll, nil
}

// NoModelList tells whether an address answered that it has no list of models,
// which a service at an address of the person's may lack. The hosted ones have
// theirs, so there it is a refusal like any other.
func NoModelList(p Provider, err error) bool {
	var he *HTTPError
	if !errors.As(err, &he) || Hosted(p.Kind()) {
		return false
	}
	return he.Status == http.StatusNotFound || he.Status == http.StatusMethodNotAllowed || he.Status == http.StatusNotImplemented
}

// Words is what a call that failed says to a person: the provider's own words,
// or why it was not reached, without the request around them.
func Words(err error) string {
	var he *HTTPError
	var ae *anthropic.Error
	var ue *url.Error
	switch {
	case errors.As(err, &he):
		if w := said(he.Body); w != "" {
			return w
		}
		return "HTTP " + strconv.Itoa(he.Status)
	case errors.As(err, &ae):
		if w := said(ae.RawJSON()); w != "" {
			return w
		}
		return "HTTP " + strconv.Itoa(ae.StatusCode)
	case errors.As(err, &ue):
		return ue.Err.Error()
	}
	return err.Error()
}
