package infra

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/orchestrator"
)

// A container with sleepAfterMin shows as idle ("Asleep") once nobody
// reaches it, keeps its route ready, and wakes for a connection that comes
// by its own service or by a service that finds it by labels. The setting
// is a field like any other: edited alone, it is kept; a copy refuses it.
func TestDeploymentSleepSetting(t *testing.T) {
	m := workloadManager(t)
	orchestrator.SleepUnit = 500 * time.Millisecond
	t.Cleanup(func() { orchestrator.SleepUnit = time.Minute })
	ctx := context.Background()
	ws := domain.SystemWorkspaceID

	dep := resource.Object{Kind: "container", Name: "nap", Labels: map[string]string{"app": "nap"}, Spec: serveSpec(map[string]any{"sleepAfterMin": 2})}
	if _, err := m.Create(ctx, ws, dep, Opts{}); err != nil {
		t.Fatal(err)
	}
	for _, o := range []resource.Object{
		{Kind: "service", Name: "naps", Spec: map[string]any{"match": map[string]any{"app": "nap"}, "ports": []any{map[string]any{"port": 80, "targetPort": 8080}}}},
		{Kind: "route", Name: "nap", Spec: map[string]any{"host": "nap.example.com", "to": map[string]any{"service": "nap"}}},
	} {
		if _, err := m.Create(ctx, ws, o, Opts{}); err != nil {
			t.Fatal(err)
		}
	}
	asleep := func() {
		t.Helper()
		o := waitState(t, m, ws, "container", "nap", resource.StateIdle)
		if o.Status.Reason != "Asleep" {
			t.Fatalf("status: %+v", o.Status)
		}
	}
	asleep()
	if r, _ := m.Get(ctx, ws, "route", "nap"); r.Status.State != resource.StateReady {
		t.Fatalf("the route of a sleeping container: %+v", r.Status)
	}
	// Its services say asleep, not "no copy is ready": nothing is wrong.
	for _, name := range []string{"nap", "naps"} {
		if sv, err := m.Get(ctx, ws, "service", name); err != nil || sv.Status.State != resource.StateIdle || sv.Status.Reason != "Asleep" {
			t.Fatalf("service %s of a sleeping container: %+v %v", name, sv.Status, err)
		}
	}
	answers := func(service string, port int) {
		t.Helper()
		dctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		c, err := m.Workloads().DialService(dctx, ws, service, port)
		if err != nil {
			t.Fatalf("dial %s: %v", service, err)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(10 * time.Second))
		fmt.Fprintf(c, "GET / HTTP/1.0\r\n\r\n")
		if b, _ := io.ReadAll(c); len(b) == 0 {
			var ne net.Error
			t.Fatalf("%s did not answer (%v)", service, errors.As(err, &ne))
		}
	}
	answers("nap", 8080)
	asleep()
	answers("naps", 80) // found by labels while it sleeps
	if o, _ := m.Get(ctx, ws, "container", "nap"); o.Status.State == resource.StateIdle {
		t.Fatalf("still asleep after a connection: %+v", o.Status)
	}

	// Edited alone, the setting is stored and shown.
	if _, err := m.Edit(ctx, ws, "container", "nap", resource.Object{Spec: map[string]any{"sleepAfterMin": 45}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	if o, _ := m.Get(ctx, ws, "container", "nap"); fmt.Sprint(o.Spec["sleepAfterMin"]) != "45" {
		t.Fatalf("sleepAfterMin after the edit: %v", o.Spec["sleepAfterMin"])
	}
	ends := resource.Object{Kind: "container", Name: "solo", Spec: serveSpec(map[string]any{"sleepAfterMin": 5, "restart": "never"})}
	if _, err := m.Create(ctx, ws, ends, Opts{}); err == nil {
		t.Fatal("a container that ends took sleepAfterMin")
	}
}
