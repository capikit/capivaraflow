package scheduler

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
)

// Every new entry of a feed starts a run, also when more came at once than
// one run takes: the others go in runs of their own, oldest first.
func TestFeedStartsWithEveryNewEntry(t *testing.T) {
	last := 3
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<rss version="2.0"><channel><title>News</title>`)
		for i := last; i > 0; i-- { // the newest first, as feeds do
			fmt.Fprintf(w, `<item><title>n%d</title><guid>%d</guid></item>`, i, i)
		}
		fmt.Fprint(w, `</channel></rss>`)
	}))
	defer srv.Close()
	aw := store.ActiveWorkflow{Workflow: domain.Workflow{ID: "wf", WorkspaceID: "ws"}, Version: domain.WorkflowVersion{ID: "v1"}}
	n := domain.Node{ID: "t", Type: "trigger.feed", Params: map[string]any{"url": srv.URL, "maxPerCheck": 2.0}}
	check := func(n domain.Node, st *memStore) string {
		q := &queued{}
		New(st, q, slog.New(slog.NewTextHandler(io.Discard, nil))).pollFeed(aw, n)
		var runs []string
		for _, ex := range q.runs {
			var titles []string
			for _, e := range ex.TriggerData["entries"].([]any) {
				titles = append(titles, fmt.Sprint(e.(domain.Item)["title"]))
			}
			runs = append(runs, strings.Join(titles, " "))
		}
		return strings.Join(runs, " | ")
	}
	st := &memStore{}
	if got := check(n, st); got != "" {
		t.Errorf("what was there before starts nothing: %s", got)
	}
	last = 8
	if got := check(n, st); got != "n4 n5 | n6 n7 | n8" {
		t.Errorf("five new ones, two a run: %s", got)
	}
	if got := check(n, st); got != "" {
		t.Errorf("nothing new: %s", got)
	}
	n.Params["firstCheck"], n.Params["maxPerCheck"] = "emit", 0.0
	if got := check(n, &memStore{}); got != "n1 n2 n3 n4 n5 n6 n7 n8" {
		t.Errorf("starting with what is there: %s", got)
	}
}
