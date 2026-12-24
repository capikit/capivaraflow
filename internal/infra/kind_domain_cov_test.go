package infra

import (
	"context"
	"errors"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
)

func TestDomainClaimEdges(t *testing.T) {
	m, st := domainSetup(t)
	ctx := context.Background()
	route := func(ws, name, host string) error {
		_, err := m.SaveRoute(ctx, domain.Route{WorkspaceID: ws, Name: name, Host: host, App: "shop"})
		return err
	}
	claim := func(ws, d string) error {
		_, err := m.Create(ctx, ws, resource.Object{Kind: "domain", Name: d}, Opts{})
		return err
	}

	// A route another workspace has without a claim keeps the domain from
	// being claimed.
	if _, err := st.SaveRoute(ctx, domain.Route{WorkspaceID: "b", Name: "old", Host: "shop.example.org", App: "shop"}); err != nil {
		t.Fatal(err)
	}
	if err := claim("a", "example.org"); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "another workspace has a route at shop.example.org") {
		t.Fatalf("claim over another's route: %v", err)
	}

	// A public suffix as a route's host claims nothing.
	if got := m.claimFor("github.io"); got != "github.io" {
		t.Fatalf("claim for a public suffix: %q", got)
	}
	if err := route("a", "gh", "github.io"); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "public suffix") {
		t.Fatalf("a route at a public suffix: %v", err)
	}

	// Part of the domain is another's: only the name is claimed; and a name
	// that holds another's claim cannot be had at all.
	if err := claim("b", "deep.x.example.com"); err != nil {
		t.Fatal(err)
	}
	if err := route("a", "y", "y.example.com"); err != nil {
		t.Fatalf("a name beside another's claim: %v", err)
	}
	if _, err := m.Get(ctx, "a", "domain", "y.example.com"); err != nil {
		t.Fatalf("the name alone was not claimed: %v", err)
	}
	if _, err := m.Get(ctx, "a", "domain", "example.com"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("the whole domain was claimed: %v", err)
	}
	err := route("a", "x", "x.example.com")
	if !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "overlaps deep.x.example.com") {
		t.Fatalf("a name over another's claim: %v", err)
	}
	var ve *domain.ValidationError
	if !errors.As(err, &ve) || ve.Field != "host" {
		t.Fatalf("the field: %#v", err)
	}

	// A project the workspace does not have.
	if _, err := m.SaveRoute(WithProject(ctx, "bogus"), domain.Route{WorkspaceID: "a", Name: "p", Host: "p.y.example.com", App: "shop"}); err == nil {
		t.Fatal("a route in a bogus project")
	}
	if err := m.DeleteRoute(ctx, "a", "no-such-route"); err == nil {
		t.Fatal("delete a route that is not there")
	}

	// A closed store: every way to a claim says so.
	st.Close()
	if err := m.checkClaim(ctx, "a", "example.net"); err == nil {
		t.Fatal("check a claim on a closed store")
	}
	if err := m.routeDomain(ctx, domain.Route{WorkspaceID: "a", Host: "z.example.net"}, true); err == nil {
		t.Fatal("route domain on a closed store")
	}
	if err := m.routeFree(ctx, domain.Route{WorkspaceID: "a", Name: "z", Host: "z.example.net", App: "shop"}); err == nil {
		t.Fatal("route free on a closed store")
	}
	k := domainKind{m}
	if _, err := k.List(ctx, "a"); err == nil {
		t.Fatal("list domains on a closed store")
	}
	if err := k.Remove(ctx, "a", resource.Object{Kind: "domain", Name: "y.example.com"}, Opts{}); err == nil {
		t.Fatal("remove a domain on a closed store")
	}
}
