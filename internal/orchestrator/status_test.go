package orchestrator

import (
	"testing"
	"time"

	"capivaraflow/internal/domain"
)

// A copy seen running the definition from before a change is not ready for
// the new one, though no pass looked at it yet.
func TestStatusRightAfterAChange(t *testing.T) {
	o := New(nil, nil, nil)
	svc := domain.Service{ID: "s", Name: "db", Image: "db:1", Replicas: 1}
	st := o.stateOf(svc)
	st.replicas = []domain.ServiceReplica{{ID: "a", State: "running", Current: true, Ready: true}}
	if s := o.Status(svc); s.Ready != 1 || s.Updating {
		t.Errorf("before: %+v", s)
	}
	now := time.Now()
	svc.RestartedAt = &now
	for _, when := range []string{"saved", "being looked at"} {
		if s := o.Status(svc); s.Ready != 0 || !s.Updating || s.Replicas[0].Current {
			t.Errorf("%s: %+v", when, s)
		}
		o.stateOf(svc)
	}
}
