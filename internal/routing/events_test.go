package routing

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/events"
)

// memEvents keeps what the recorder writes.
type memEvents struct {
	mu  sync.Mutex
	evs []domain.InfraEvent
}

func (m *memEvents) SaveInfraEvents(_ context.Context, evs []domain.InfraEvent, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.evs = append(m.evs, evs...)
	return nil
}
func (m *memEvents) InfraEvents(context.Context, domain.InfraEventQuery) ([]domain.InfraEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]domain.InfraEvent(nil), m.evs...), nil
}
func (m *memEvents) CapInfraEvents(context.Context, string, string, string, int) error { return nil }
func (m *memEvents) ExpireInfraEvents(context.Context, time.Time) (int64, error)       { return 0, nil }

// A failed and then issued certificate is recorded on the routes of its
// host that have automatic HTTPS, and on no other route.
func TestCertificateEvents(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	rr := New(routes{
		{ID: "r1", WorkspaceID: "ws", Name: "shop", Host: "shop.example.com", Path: "/", Service: "web", Port: 80},
		{ID: "r2", WorkspaceID: "ws", Name: "plain", Host: "plain.example.com", Path: "/", Service: "web", Port: 80, TLS: domain.TLSOff},
	}, NoServices{}, log)
	mem := &memEvents{}
	rec := events.New(mem, log)
	rr.UseEvents(rec)
	certs := NewCerts(ACMEConfig{Log: log})
	rr.SetTLS(TLSOptions{ACME: certs, HTTPS: true})
	if err := rr.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	certs.record("shop.example.com", nil, errors.New("acme: rate limited"))
	certs.record("shop.example.com", nil, nil)
	var got []domain.InfraEvent
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline) && len(got) < 2; time.Sleep(20 * time.Millisecond) {
		got, _ = rec.List(context.Background(), domain.InfraEventQuery{})
	}
	if len(got) != 2 {
		t.Fatalf("events: %+v", got)
	}
	reasons := map[string]domain.InfraEvent{}
	for _, e := range got {
		if e.ObjectID != "r1" || e.Kind != domain.EventKindDomain {
			t.Fatalf("wrong object: %+v", e)
		}
		reasons[e.Reason] = e
	}
	if reasons[domain.ReasonCertFailed].Type != domain.EventWarning || reasons[domain.ReasonCertIssued].Type != domain.EventNormal {
		t.Fatalf("events: %+v", got)
	}
}
