package domain

import "testing"

// Sleeping, like replicas, is not part of a revision: a rollback keeps
// what the deployment has now.
func TestFromRevisionKeepsSleeping(t *testing.T) {
	cur := Service{ID: "1", Name: "web", Image: "app:2", Replicas: 2, SleepAfterMin: 30}
	if got := cur.FromRevision(Service{Image: "app:1", SleepAfterMin: 0}); got.SleepAfterMin != 30 || got.Image != "app:1" {
		t.Fatalf("rollback changed sleeping: %+v", got)
	}
	cur.SleepAfterMin = 0
	if got := cur.FromRevision(Service{Image: "app:1", SleepAfterMin: 5}); got.SleepAfterMin != 0 {
		t.Fatalf("rollback brought sleeping back: %+v", got)
	}
}
