package ctl

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes/core"
)

// trial judges what the assistant left in a scenario's project: what it is
// made of, and what it does when used as the people it is for would use it.
type trial struct {
	c       *Client
	ctx     context.Context
	project string
	flow    string            // the workflow of the conversation
	given   map[string]string // tables that were there before
	flows   []domain.Workflow
	apps    []domain.App
	seen    map[string]bool // runs already judged

	problems []string
}

// runWait is the longest one run of a scenario may take.
const runWait = 3 * time.Minute

func (t *trial) problem(format string, args ...any) {
	t.problems = append(t.problems, short(fmt.Sprintf(format, args...)))
}

// look reads what is in the project now. The runs there are already are the
// assistant's own tests, not what a scenario starts.
func (t *trial) look() error {
	var before []execution
	if err := t.c.Do(t.ctx, "GET", t.c.ws("/executions?limit=200&workflowId="+t.flow), nil, &before); err != nil {
		return err
	}
	for _, ex := range before {
		t.seen[ex.ID] = true
	}
	d, err := t.c.projectDetailCtx(t.ctx, t.project)
	if err != nil {
		return err
	}
	t.flows, t.apps = nil, nil
	for _, w := range d.Workflows {
		var full domain.Workflow
		if err := t.c.Do(t.ctx, "GET", t.c.ws("/workflows/"+w.ID), nil, &full); err != nil {
			return err
		}
		t.flows = append(t.flows, full)
	}
	var list []domain.App
	if err := t.c.Do(t.ctx, "GET", t.c.ws("/apps?project="+url.QueryEscape(t.project)), nil, &list); err != nil {
		return err
	}
	for _, a := range list {
		var full domain.App
		if err := t.c.Do(t.ctx, "GET", t.c.ws("/apps/"+a.ID), nil, &full); err != nil {
			return err
		}
		t.apps = append(t.apps, full)
	}
	return nil
}

// workflow is the one of the conversation.
func (t *trial) workflow() domain.Workflow {
	for _, w := range t.flows {
		if w.ID == t.flow {
			return w
		}
	}
	return domain.Workflow{ID: t.flow}
}

// judge compares what the work is made of with what is expected.
func (t *trial) judge(e expectation) {
	has := map[string]bool{}
	var settings strings.Builder
	open := false
	for _, w := range t.flows {
		for _, n := range w.Graph.Nodes {
			if n.Disabled {
				continue
			}
			has[n.Type] = true
			open = open || n.Type == "trigger.form"
			fmt.Fprintln(&settings, n.Name, jsonText(n.Params))
		}
	}
	for _, a := range t.apps {
		open = open || a.Access == domain.AppPublic
		for _, p := range a.Pages {
			fmt.Fprintln(&settings, p.Title)
			for _, b := range p.AllBlocks() {
				has["app."+b.Type] = true
				fmt.Fprintln(&settings, jsonText(b.Props))
			}
		}
	}
	for _, want := range e.Steps {
		found := false
		for _, kind := range strings.Split(want, "|") {
			found = found || has[strings.TrimSpace(kind)]
		}
		if !found {
			t.problem("no %s", strings.ReplaceAll(want, "|", " or "))
		}
	}
	steps := 0
	for _, n := range t.workflow().Graph.Nodes {
		if !n.Disabled {
			steps++
		}
	}
	if e.MinSteps > 0 && steps < e.MinSteps {
		t.problem("%d steps, at least %d expected", steps, e.MinSteps)
	}
	if e.MaxSteps > 0 && steps > e.MaxSteps {
		t.problem("%d steps, at most %d expected", steps, e.MaxSteps)
	}
	for _, want := range e.Mentions {
		if !says(settings.String(), want) {
			t.problem("nothing in its steps or apps mentions %q", fmt.Sprint(want))
		}
	}
	if e.Public != nil && *e.Public != open {
		if open {
			t.problem("it is open to everybody, and nobody asked for that")
		} else {
			t.problem("nothing of it opens without signing in")
		}
	}
}

// use runs what was built and looks at what it did.
func (t *trial) use(e expectation) {
	if e.CheckRun {
		var data map[string]any
		if len(e.Requests) > 0 { // what its webhook would get
			data = map[string]any{"body": e.Requests[0].Send, "query": map[string]any{}, "headers": map[string]any{}, "method": "POST"}
		}
		t.checkRun(data, e.Plans)
	}
	if len(e.Forms) > 0 {
		t.publishCalled()
	}
	for _, r := range e.Requests {
		t.request(r)
	}
	for _, f := range e.Forms {
		t.form(f)
	}
	for range e.Runs {
		id, err := t.start(map[string]any{})
		if err != nil {
			t.problem("the draft did not run: %v", err)
			return
		}
		ex, err := t.settle(id, nil)
		if why := failure(ex, err); why != "" {
			t.problem("the run %s", why)
		}
	}
	t.tables(e)
	if e.Filled {
		t.blocks()
	}
}

func (t *trial) start(run map[string]any) (string, error) {
	var started struct {
		ExecutionID string `json:"executionId"`
	}
	err := t.c.Do(t.ctx, "POST", t.c.ws("/workflows/"+t.flow+"/run"), run, &started)
	t.seen[started.ExecutionID] = true
	return started.ExecutionID, err
}

// checkRun has the draft say what it would do, without doing it.
func (t *trial) checkRun(data map[string]any, plans []any) {
	id, err := t.start(map[string]any{"check": true, "triggerData": data})
	if err != nil {
		t.problem("the check run did not start: %v", err)
		return
	}
	ex, err := t.settle(id, nil)
	if why := failure(ex, err); why != "" {
		t.problem("the check run %s", why)
		return
	}
	var would []string
	for _, r := range ex.NodeRuns {
		would = append(would, jsonText(r.Output))
	}
	for _, want := range plans {
		if !says(strings.Join(would, "\n"), want) {
			t.problem("the check run has no %v in what it would do", want)
		}
	}
}

// failure says how a run went wrong; "" when it did not.
func failure(ex execution, err error) string {
	if err != nil {
		return err.Error()
	}
	if ex.Status == "success" {
		return ""
	}
	for _, r := range ex.NodeRuns {
		if r.Status == "error" {
			return fmt.Sprintf("ended in %s at the step %q: %s", ex.Status, r.NodeName, r.Error)
		}
	}
	return "ended in " + ex.Status + ": " + ex.Error
}

// settle follows a run to its end, answering what it stops at as a person
// would.
func (t *trial) settle(id string, approve *bool) (execution, error) {
	stop := func(ex execution, format string, args ...any) (execution, error) {
		_ = t.c.Do(context.WithoutCancel(t.ctx), "POST", t.c.ws("/executions/"+id+"/stop"), nil, nil)
		return ex, fmt.Errorf(format, args...)
	}
	answered := map[string]bool{}
	for end := time.Now().Add(runWait); ; {
		ex, err := t.c.execution(t.ctx, id)
		if err != nil || finished(ex.Status) {
			return ex, err
		}
		var waits []wait
		if err := t.c.Do(t.ctx, "GET", t.c.ws("/waits?execution="+url.QueryEscape(id)), nil, &waits); err != nil {
			return ex, err
		}
		for _, w := range waits {
			if answered[w.ID] {
				continue
			}
			answered[w.ID] = true
			answer := map[string]any{"data": map[string]any{}} // a pause until a date ends now
			switch {
			case w.Kind == "webhook":
				return stop(ex, "waits for a call at %q, and the scenario makes none", w.NodeName)
			case w.Kind == "approval" && approve == nil:
				return stop(ex, "waits for an approval at %q, and the scenario gives none", w.NodeName)
			case w.Kind == "approval":
				answer = map[string]any{"decision": map[bool]string{true: "approved", false: "rejected"}[*approve]}
			}
			if err := t.c.Do(t.ctx, "POST", t.c.ws("/waits/"+url.PathEscape(w.ID)), answer, nil); err != nil {
				return stop(ex, "did not take the answer to %q: %v", w.NodeName, err)
			}
		}
		if time.Now().After(end) {
			return stop(ex, "was still going after %s", runWait)
		}
		select {
		case <-t.ctx.Done():
			return ex, t.ctx.Err()
		case <-time.After(min(scenarioPoll, 500*time.Millisecond)):
		}
	}
}

// answer is what the server answered to a request.
type answer struct {
	status int
	text   string
	err    error
}

// send makes a request the way a visitor or another system does. Only the
// server's own routes get the key of whoever runs the scenario: a webhook
// keeps the headers it receives.
func (t *trial) send(method, path string, body any) answer {
	var data io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return answer{err: err}
		}
		data = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(t.ctx, method, t.c.Server+path, data)
	if err != nil {
		return answer{err: err}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "capivaraflow-ctl")
	if strings.HasPrefix(path, "/api/v1/") {
		req.Header.Set("Authorization", "Bearer "+t.c.Token)
		req.Header.Set("X-Requested-With", "capivaraflow")
	}
	hc := *t.c.http
	hc.Timeout = runWait
	resp, err := hc.Do(req)
	if err != nil {
		return answer{err: err}
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return answer{resp.StatusCode, string(b), err}
}

// sending makes a request that may start a run and follows that run to its
// end, since the request may only be answered then.
func (t *trial) sending(approve *bool, request func() answer) (answer, execution, error) {
	got := make(chan answer, 1)
	go func() { got <- request() }()
	var a answer
	arrived := false
	var late time.Time // when a run would have begun by now
	for {
		var runs []execution
		if err := t.c.Do(t.ctx, "GET", t.c.ws("/executions?limit=10&workflowId="+t.flow), nil, &runs); err != nil {
			return a, execution{}, err
		}
		for _, ex := range runs {
			if t.seen[ex.ID] {
				continue
			}
			t.seen[ex.ID] = true
			ex, err := t.settle(ex.ID, approve)
			if !arrived {
				a = <-got
			}
			return a, ex, err
		}
		if arrived && (a.err != nil || a.status >= 400 || time.Now().After(late)) {
			return a, execution{}, nil // nothing ran
		}
		select {
		case <-t.ctx.Done():
			return a, execution{}, t.ctx.Err()
		case a = <-got:
			arrived, late = true, time.Now().Add(2*scenarioPoll)
		case <-time.After(min(scenarioPoll, 200*time.Millisecond)):
		}
	}
}

// trigger is the workflow's step of a type, at an address of its own (the one
// it was given may be another draft's too, which would answer instead) and
// with no secret to send.
func (t *trial) trigger(kind string) (domain.Node, string, error) {
	for _, n := range t.workflow().Graph.Nodes {
		if n.Type != kind || n.Disabled {
			continue
		}
		path := "scenario-" + strings.ToLower(t.flow)
		params := map[string]any{"path": path}
		if secret, _ := n.Params["secret"].(string); secret != "" {
			params["secret"] = ""
		}
		return n, path, t.c.Do(t.ctx, "POST", t.c.ws("/workflows/"+t.flow+"/patch"), map[string]any{
			"operations": []map[string]any{{"op": "update_node", "id": n.ID, "params": params}}}, nil)
	}
	return domain.Node{}, "", errors.New("no such step")
}

// request calls the workflow's webhook and reads the answer.
func (t *trial) request(r tryRequest) {
	hook, path, err := t.trigger("trigger.webhook")
	if err != nil {
		t.problem("nothing could be sent to its webhook: %v", err)
		return
	}
	method, _ := hook.Params["method"].(string)
	if method == "" || method == "ANY" {
		method = "POST"
	}
	path = "/webhook-test/" + path
	var body any = r.Send
	if method == "GET" || method == "DELETE" {
		q := url.Values{}
		for k, v := range r.Send {
			q.Set(k, fmt.Sprint(v))
		}
		path, body = path+"?"+q.Encode(), nil
	}
	sent := inWords(r.Send)
	a, ex, err := t.sending(r.Approve, func() answer { return t.send(method, path, body) })
	if a.err != nil {
		t.problem("the request %s got no answer: %v", sent, a.err)
		return
	}
	if ex.ID == "" && err == nil {
		t.problem("the request %s started nothing; the answer was %d %s", sent, a.status, a.text)
		return
	}
	if why := failure(ex, err); why != "" {
		t.problem("the run of the request %s %s", sent, why)
	}
	if r.Status != 0 && a.status != r.Status {
		t.problem("the request %s was answered with %d, not %d: %s", sent, a.status, r.Status, a.text)
	}
	for _, want := range r.Says {
		if !says(plainText(a.text), want) {
			t.problem("the answer to %s does not say %q: %s", sent, fmt.Sprint(want), a.text)
		}
	}
}

// plainText is an answer as people read it: JSON escapes undone.
func plainText(s string) string {
	var v any
	if json.Unmarshal([]byte(s), &v) != nil {
		return s
	}
	return jsonText(v)
}

func jsonText(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSpace(b.String())
}

// formField is a field of a form of either kind.
type formField struct {
	Key     string // what its answer is sent under
	Label   string
	Options []string
}

// formOf finds the form the assistant made: a block of an app, one open to
// everybody first, or a hosted form. send hands it the answers; an app's form
// is answered when all it started is done, a hosted one starts a run (runs).
func (t *trial) formOf() (fields []formField, runs bool, send func(map[string]any) answer) {
	apps := slices.Clone(t.apps)
	slices.SortStableFunc(apps, func(a, b domain.App) int {
		open := func(x domain.App) int { return map[bool]int{true: 0, false: 1}[x.Access == domain.AppPublic] }
		return open(a) - open(b)
	})
	for _, a := range apps {
		for _, p := range a.Pages {
			for _, b := range p.AllBlocks() {
				if b.Type != "form" {
					continue
				}
				list, _ := b.Props["fields"].([]any)
				for _, f := range list {
					m, _ := f.(map[string]any)
					col, _ := m["column"].(string)
					label, _ := m["label"].(string)
					fields = append(fields, formField{Key: col, Label: label, Options: core.Choices(m["options"])})
				}
				path := "/api/v1/apps/" + a.ID + "/blocks/" + url.PathEscape(b.ID) + "/submit"
				return fields, false, func(v map[string]any) answer { return t.send("POST", path, map[string]any{"values": v}) }
			}
		}
	}
	n, path, err := t.trigger("trigger.form")
	if err != nil {
		return nil, false, nil
	}
	for _, f := range core.FormFrom(n.Params).Fields {
		fields = append(fields, formField{Key: f.Name, Label: f.Label, Options: f.Options})
	}
	return fields, true, func(v map[string]any) answer {
		return t.send("POST", "/api/v1/forms/"+path+"?test=1", map[string]any{"values": v})
	}
}

// form fills in the form as a visitor would.
func (t *trial) form(f tryForm) {
	fields, runs, send := t.formOf()
	if send == nil {
		t.problem("there is no form to fill in")
		return
	}
	values, sent := map[string]any{}, inWords(f.Fill)
	for words, v := range f.Fill {
		i := slices.IndexFunc(fields, func(ff formField) bool { return says(ff.Label+" "+ff.Key, words) })
		if i < 0 {
			var there []string
			for _, ff := range fields {
				there = append(there, ff.Label)
			}
			t.problem("the form has no field for %q; it asks for %s", words, strings.Join(there, ", "))
			return
		}
		for _, o := range fields[i].Options { // chosen from the list, as it is written there
			if says(o, v) {
				v = o
				break
			}
		}
		values[fields[i].Key] = v
	}
	before := t.rows()
	var a answer
	var ex execution
	var err error
	if runs {
		a, ex, err = t.sending(f.Approve, func() answer { return send(values) })
	} else {
		a = send(values)
	}
	if a.err != nil {
		t.problem("the form with %s got no answer: %v", sent, a.err)
		return
	}
	if f.Refused {
		if a.status < 400 && len(t.rows()) > len(before) {
			t.problem("the form took %s, which it should refuse", sent)
		}
		return
	}
	if a.status >= 400 {
		t.problem("the form did not take %s: %d %s", sent, a.status, a.text)
		return
	}
	if ex.ID != "" || err != nil {
		if why := failure(ex, err); why != "" {
			t.problem("the run of the form with %s %s", sent, why)
		}
	}
}

// publishCalled publishes the workflows that only run when something calls
// them: a person would, when told that the form needs it.
func (t *trial) publishCalled() {
	for _, w := range t.flows {
		calls := slices.ContainsFunc(w.Graph.Nodes, func(n domain.Node) bool { return n.Type == "trigger.called" })
		if !calls || w.PublishedVersionID != nil {
			continue
		}
		if err := t.c.Do(t.ctx, "POST", t.c.ws("/workflows/"+w.ID+"/publish"), map[string]any{}, nil); err != nil {
			t.problem("the workflow %q could not be published: %v", w.Name, err)
		}
	}
}

// madeTable is a table the assistant or its workflow made.
type madeTable struct {
	name string
	rows []map[string]any
}

// made reads every table of the project but those the scenario started from.
func (t *trial) made() (out []madeTable) {
	var tables []tableInfo
	if err := t.c.Do(t.ctx, "GET", t.c.ws("/tables?project="+url.QueryEscape(t.project)), nil, &tables); err != nil {
		t.problem("its tables could not be read: %v", err)
		return nil
	}
	for _, table := range tables {
		if _, given := t.given[table.Name]; given {
			continue
		}
		var got struct {
			Rows []map[string]any `json:"rows"`
		}
		if err := t.c.Do(t.ctx, "GET", t.c.ws(tablePath(table.Name)+"/rows?limit=500"), nil, &got); err != nil {
			t.problem("the table %s could not be read: %v", table.Name, err)
			continue
		}
		out = append(out, madeTable{table.Name, got.Rows})
	}
	return out
}

func (t *trial) rows() (out []map[string]any) {
	for _, table := range t.made() {
		out = append(out, table.rows...)
	}
	return out
}

// tables looks for what is expected in the tables it made.
func (t *trial) tables(e expectation) {
	if len(e.Rows) == 0 && e.MinRows == 0 && e.Unique == "" {
		return
	}
	tables := t.made()
	var rows []map[string]any
	for _, table := range tables {
		rows = append(rows, table.rows...)
	}
	if len(rows) < e.MinRows {
		t.problem("%d rows in the tables it made, at least %d expected", len(rows), e.MinRows)
	}
	for _, want := range e.Rows {
		if slices.ContainsFunc(rows, func(r map[string]any) bool { return holdsRow(r, want) }) {
			continue
		}
		near := "there are none"
		for _, r := range rows { // the row about the same thing says what went wrong
			if holdsRow(r, want[:1]) {
				near = "the nearest is " + inWords(r)
				break
			} else if near == "there are none" {
				near = "one of them is " + inWords(r)
			}
		}
		t.problem("no row with %s in the tables it made; %s", inWords(want), near)
	}
	if e.Unique != "" {
		t.unique(tables, strings.Split(e.Unique, "|"))
	}
}

// unique looks for a value that is twice in a column: of each table, the first
// of these columns that it has.
func (t *trial) unique(tables []madeTable, columns []string) {
	found := false
	for _, table := range tables {
		for _, column := range columns {
			seen := map[string]bool{}
			for _, r := range table.rows {
				for name, v := range r {
					if v == nil || domain.Fold(name) != domain.Fold(strings.TrimSpace(column)) {
						continue
					}
					if key := fmt.Sprint(v); !seen[key] {
						seen[key] = true
						continue
					}
					t.problem("%s %q is more than once in the table %s", name, fmt.Sprint(v), table.name)
					return
				}
			}
			if len(seen) > 0 {
				found = true
				break
			}
		}
	}
	if !found {
		t.problem("no table it made has a column %s with something in it", strings.Join(columns, " or "))
	}
}

// blocks looks at what each block of its apps shows.
func (t *trial) blocks() {
	looked := false
	for _, a := range t.apps {
		for _, p := range a.Pages {
			for _, b := range p.AllBlocks() {
				if !slices.Contains([]string{"stat", "gauge", "chart", "table", "list"}, b.Type) {
					continue
				}
				looked = true
				var got struct {
					Value  any   `json:"value"`
					Points []any `json:"points"`
					Rows   []any `json:"rows"`
				}
				path := "/apps/" + a.ID + "/blocks/" + url.PathEscape(b.ID) + "/data?tz=" + url.QueryEscape(localZone())
				title, _ := b.Props["title"].(string)
				if title == "" {
					title, _ = b.Props["label"].(string)
				}
				if err := t.c.Do(t.ctx, "GET", path, nil, &got); err != nil {
					t.problem("the %s %q of the app %q fails: %v", b.Type, title, a.Name, err)
				} else if got.Value == nil && len(got.Points) == 0 && len(got.Rows) == 0 {
					t.problem("the %s %q of the app %q shows nothing", b.Type, title, a.Name)
				}
			}
		}
	}
	if !looked {
		t.problem("it has no app that shows data")
	}
}
