package ctl

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// capi infra build run --wait ends with the build it started: not with one
// that ended before, and not with one that began after.
func TestBuildRunWaits(t *testing.T) {
	every := waitEvery
	waitEvery = time.Millisecond
	t.Cleanup(func() { waitEvery = every })

	// A build as the server answers it, minutes after 14:00.
	build := func(state, message string, started, built int) string {
		at := func(min int) string {
			if min == 0 {
				return "null"
			}
			return fmt.Sprintf(`"2026-12-29T14:%02d:00.5Z"`, min)
		}
		return fmt.Sprintf(`{"kind":"build","name":"shop","spec":{},"status":{"state":%q,"message":%q,
			"details":{"image":"local/shop:latest","startedAt":%s,"builtAt":%s,"steps":5,"cached":2}}}`, state, message, at(started), at(built))
	}
	const failure = "line 3 (RUN make): the command failed with exit code 2"
	log := `{"status":"failed","output":"` + strings.Repeat(`an early line\n`, 30) + `RUN make\n  no rule to make it\nerror: ` + failure + `\n"}`
	for name, c := range map[string]struct {
		args         []string
		answers      []string // to show; the last one is repeated
		out, errOut  string
		failed       string
		lacks, asked string
	}{
		"built": {args: []string{"--wait"}, answers: []string{build("progressing", "", 10, 5), build("progressing", "", 10, 5), build("ready", "", 10, 12)},
			out: "built local/shop:latest: 5 steps, 2 from cache, 2m0s\n"},
		"without cache": {args: []string{"--wait", "--no-cache"}, answers: []string{build("ready", "", 10, 12)}, asked: `"noCache":true`,
			out: "built local/shop:latest: 5 steps, 2 from cache, 2m0s\n"},
		"failed": {args: []string{"--wait"}, answers: []string{build("progressing", "", 10, 5), build("failed", failure, 10, 5)},
			errOut: "RUN make\n  no rule to make it\n", lacks: "error: line 3", failed: "building shop failed: " + failure},
		"built, and its definition changed meanwhile": {args: []string{"--wait"}, answers: []string{build("progressing", "", 12, 11)},
			out: "built local/shop:latest: 5 steps, 2 from cache; another build of it began since\n"},
		"failed, and its definition changed meanwhile": {args: []string{"--wait"}, answers: []string{build("progressing", "", 12, 5)},
			lacks: "RUN make", failed: "building shop failed, and another build of it began since"},
		"too long": {args: []string{"--wait", "--timeout", "30ms"}, answers: []string{build("progressing", "", 10, 5)},
			failed: "stopped waiting; shop is still being built: capi infra build logs shop"},
		"deleted":     {args: []string{"--wait"}, answers: []string{""}, failed: "there is no build shop"},
		"as json":     {args: []string{"--wait", "-o", "json"}, answers: []string{build("ready", "", 10, 12)}, out: `"state": "ready"`, lacks: "built local/shop:latest"},
		"no wait":     {out: "state: progressing"},
		"a dry run":   {args: []string{"--wait", "--dry-run"}, asked: `"dryRun":true`, out: "build shop would start\n"},
		"only a time": {args: []string{"--timeout", "5m"}, failed: "--timeout says how long --wait waits"},
	} {
		t.Run(name, func(t *testing.T) {
			shown, asked := 0, ""
			covServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				path := strings.TrimPrefix(r.URL.Path, "/api/v1/workspaces/"+testWorkspace+"/infra/build/shop")
				switch {
				case path == "/actions/run":
					body, _ := io.ReadAll(r.Body)
					asked = string(body)
					if strings.Contains(asked, `"dryRun":true`) {
						io.WriteString(w, `{"message":"build shop would start"}`)
						return
					}
					io.WriteString(w, build("progressing", "", 10, 5))
				case path == "/actions/logs":
					io.WriteString(w, log)
				case path == "" && shown < len(c.answers) && c.answers[shown] == "":
					w.WriteHeader(http.StatusNotFound)
					io.WriteString(w, `{"error":{"message":"there is no build shop"}}`)
				case path == "" && len(c.answers) > 0:
					io.WriteString(w, c.answers[min(shown, len(c.answers)-1)])
					shown++
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			})
			out, errOut, err := run(t, append([]string{"infra", "build", "run", "shop"}, c.args...)...)
			if (err == nil) != (c.failed == "") || err != nil && !strings.Contains(err.Error(), c.failed) {
				t.Errorf("error %v, want %q", err, c.failed)
			}
			if !strings.Contains(out, c.out) || c.out == "" && out != "" || strings.HasPrefix(c.out, "built") && out != c.out {
				t.Errorf("said %q, want %q", out, c.out)
			}
			if !strings.Contains(errOut, c.errOut) || strings.Count(errOut, "an early line") > 18 {
				t.Errorf("said %q in the end, want %q", errOut, c.errOut)
			}
			if c.lacks != "" && strings.Contains(out+errOut, c.lacks) {
				t.Errorf("%q in:\n%s%s", c.lacks, out, errOut)
			}
			if !strings.Contains(asked, c.asked) {
				t.Errorf("asked %s, want %s", asked, c.asked)
			}
			if len(c.answers) > 1 && shown != len(c.answers) {
				t.Errorf("looked %d times", shown)
			}
		})
	}
}
