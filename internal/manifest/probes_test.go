package manifest

import "testing"

// Files with health checks and stop and log settings export exactly as
// written (apply, then export, gives the same file).
func TestInfraLifecycleRoundTrip(t *testing.T) {
	for _, src := range []string{
		`application: api
image: ghcr.io/me/api:2
replicas: 2
ports:
  - target: 8080
    port: 9090
health:
  startup:
    type: exec
    command:
      - cat
      - /tmp/started
    period_seconds: 2
    failure_threshold: 30
  readiness:
    type: http
    path: /ready
    port: 8080
    timeout_seconds: 2
  liveness:
    type: tcp
    port: 8080
    initial_delay_seconds: 10
    period_seconds: 10
network: private
restart: always
stop_signal: SIGQUIT
stop_timeout_seconds: 30
log_max_size_mb: 20
log_max_files: 5
`,
		// The short form of a readiness check stays short.
		`application: web
image: nginx:1
replicas: 1
ports:
  - target: 80
health:
  path: /health
  port: 80
network: private
restart: always
`,
		`job: render
image: alpine
network: private
timeout_seconds: 600
stop_signal: SIGINT
stop_timeout_seconds: 60
log_max_size_mb: 5
log_max_files: 2
`,
		// Retries, concurrency and the kept runs; their defaults are left out.
		`job: nightly
image: alpine
network: private
schedule: 0 3 * * *
timeout_seconds: 600
retries: 3
concurrency: replace
history_limit: 10
`,
		`job: plain
image: alpine
network: private
timeout_seconds: 3600
`,
	} {
		out, err := NormalizeInfra([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		if string(out) != src {
			t.Errorf("round trip changed the file:\n--- wrote\n%s--- got\n%s", src, out)
		}
	}
	// Defaults are inferred: the type from the fields, the port from the first one.
	s, err := ParseApplication([]byte("application: a\nimage: x\nports: [{ target: 80 }]\nhealth:\n  liveness: { path: /live }\n  readiness: { command: [\"true\"] }\nstop_signal: quit\n"))
	if err != nil {
		t.Fatal(err)
	}
	if l := s.Health.Liveness; l.Type != "http" || l.Port != 80 || s.Health.Readiness.Type != "exec" || s.StopSignal != "SIGQUIT" {
		t.Fatalf("parsed %+v %+v", s.Health.Liveness, s.Health.Readiness)
	}
	if _, err := ParseApplication([]byte("application: a\nimage: x\nstop_signal: SIGNOPE\n")); err == nil {
		t.Fatal("an unknown stop signal should fail")
	}
}

// A check written straight under health is the readiness check.
func TestHealthShortCheck(t *testing.T) {
	s, err := ParseApplication([]byte("application: db\nimage: postgres:16\nports: [{ target: 5432 }]\nhealth:\n  type: exec\n  command: [pg_isready]\n  period_seconds: 10\n  failure_threshold: 3\n"))
	if err != nil {
		t.Fatal(err)
	}
	r := s.Health.Readiness
	if r == nil || r.Type != "exec" || len(r.Command) != 1 || r.PeriodSec != 10 || r.FailureThreshold != 3 {
		t.Fatalf("readiness: %+v", r)
	}
}
