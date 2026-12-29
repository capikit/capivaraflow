package ctl

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// stop, start and restart are done to as many as are named. One that fails
// does not keep the others from being done, and the command says so and fails.
func TestActionsOnSeveral(t *testing.T) {
	const notFound = `{"error":{"code":"not_found","message":"container \"nope\" not found in this workspace"}}`
	changed := func(name string) string {
		return `{"kind":"container","name":"` + name + `","action":"updated"}`
	}
	answers := map[string]string{
		"container/web/actions/stop":       changed("web"),
		"container/worker/actions/stop":    changed("worker"),
		"container/web/actions/start":      changed("web"),
		"container/worker/actions/start":   changed("worker"),
		"container/web/actions/restart":    `{"message":"container \"web\" is restarting: its copies are replaced"}`,
		"container/worker/actions/restart": `{"message":"container \"worker\" is restarting: its copies are replaced"}`,
		"job/report/actions/stop":          `{"message":"stopping"}`,
		"job/backup/actions/stop":          `{"message":"stopping"}`,
	}
	var asked []string
	covServer(t, func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/api/v1/workspaces/"+testWorkspace+"/infra/")
		if r.Method != "POST" {
			http.NotFound(w, r)
			return
		}
		name, _, _ := strings.Cut(strings.SplitN(path, "/", 2)[1], "/")
		asked = append(asked, name)
		var in struct{ DryRun bool }
		_ = json.NewDecoder(r.Body).Decode(&in)
		switch answer := answers[path]; {
		case path == "job/idle/actions/stop":
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"error":{"code":"invalid","message":"run: no run of this job is in progress"}}`)
		case answer == "":
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, notFound)
		case in.DryRun:
			io.WriteString(w, strings.TrimSuffix(answer, "}")+`,"dryRun":true}`)
		default:
			io.WriteString(w, answer)
		}
	})

	for _, c := range []struct {
		args      string
		asked     string // who the server was asked about, in order
		out, fail string // what is printed, and why the command fails
	}{
		{"container stop web worker", "web worker", "container/web turned off\ncontainer/worker turned off\n", ""},
		{"container start web worker", "web worker", "container/web turned on\ncontainer/worker turned on\n", ""},
		{"container restart web worker", "web worker",
			"container \"web\" is restarting: its copies are replaced\ncontainer \"worker\" is restarting: its copies are replaced\n", ""},
		{"container stop web nope worker", "web nope worker", "container/web turned off\ncontainer/worker turned off\n", `container "nope" not found in this workspace`},
		{"container stop web worker web", "web worker", "container/web turned off\ncontainer/worker turned off\n", ""},
		// An answer that does not say whose it is gets the name in front.
		{"job stop report idle backup", "report idle backup", "job/report: stopping\njob/backup: stopping\n", "job/idle: run: no run of this job is in progress"},
		{"job stop report backup --run r1", "", "", "--run goes with one job, not with several"},
		// One name is answered as always.
		{"container stop web", "web", "container/web turned off\n", ""},
		{"job stop report --run r1", "report", "stopping\n", ""},
		{"container stop nope", "nope", "", `container "nope" not found in this workspace`},
		{"container stop", "", "", "requires at least 1 arg"},
		// The other actions still take one.
		{"container revisions web worker", "", "", "accepts 1 arg"},
	} {
		asked = nil
		out, _, err := run(t, strings.Fields(c.args)...)
		if out != c.out || strings.Join(asked, " ") != c.asked {
			t.Errorf("capi %s: asked about %v and printed:\n%s", c.args, asked, out)
		}
		if (err != nil) != (c.fail != "") || err != nil && !strings.Contains(err.Error(), c.fail) {
			t.Errorf("capi %s: %v, want %q", c.args, err, c.fail)
		}
	}

	// For programs, several answers are one list, also when some fail.
	for _, c := range []struct {
		args string
		want []string
	}{
		{"container stop web nope worker -o json", []string{"web", "worker"}},
		{"container stop nope nada -o json", nil},
	} {
		out, _, err := run(t, strings.Fields(c.args)...)
		var list []struct{ Name string }
		if json.Unmarshal([]byte(out), &list) != nil || len(list) != len(c.want) || err == nil {
			t.Fatalf("capi %s: %v\n%s", c.args, err, out)
		}
		for i, name := range c.want {
			if list[i].Name != name {
				t.Errorf("capi %s: %s", c.args, out)
			}
		}
	}
	if out, _, err := run(t, "container", "stop", "web", "worker", "--dry-run"); err != nil || strings.Count(out, "dryRun: true") != 2 || !strings.HasPrefix(out, "- ") {
		t.Errorf("dry run: %v\n%s", err, out)
	}
}
