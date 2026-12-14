package manifest

import "testing"

// The rollout settings round-trip through apply and export; the defaults
// (600 seconds, rollback on) are left out of the file.
func TestRolloutPolicyRoundTrip(t *testing.T) {
	src := `application: api
image: ghcr.io/me/api:2
replicas: 2
network: private
restart: always
progress_deadline_seconds: 120
auto_rollback: false
`
	out, err := NormalizeInfra([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != src {
		t.Errorf("round trip changed the file:\n--- wrote\n%s--- got\n%s", src, out)
	}
	s, err := ParseApplication([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if s.ProgressDeadlineSec != 120 || s.RollsBack() {
		t.Fatalf("parsed %+v", s.RolloutPolicy)
	}
	// auto_rollback: true is the default and is not written back.
	out, err = NormalizeInfra([]byte("application: a\nimage: x\nauto_rollback: true\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := "application: a\nimage: x\nreplicas: 1\nnetwork: private\nrestart: always\n"
	if string(out) != want {
		t.Errorf("default written:\n%s", out)
	}
	if _, err := ParseApplication([]byte("application: a\nimage: x\nprogress_deadline_seconds: -1\n")); err == nil {
		t.Fatal("a negative deadline should fail")
	}
}
