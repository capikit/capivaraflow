package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/engine"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/core"
)

// This file holds how the assistant tests what it built: run_workflow and
// get_execution, and how a run is told to a model.

// testWait is the longest the assistant waits for a test run.
const testWait = 5 * time.Minute

func (r *run) runWorkflow(in map[string]any) (any, error) {
	if err := r.blockedInPlan(); err != nil {
		return nil, err
	}
	wf, err := r.a.store.Workflow(r.ctx, r.wsID, r.flow())
	if err != nil {
		return nil, err
	}
	if len(wf.Graph.Nodes) == 0 {
		return nil, errors.New("the workflow is empty")
	}
	check, _ := in["check"].(bool)
	ex := &domain.Execution{ID: domain.NewID(), WorkspaceID: r.wsID, WorkflowID: wf.ID, Mode: domain.ModeAgent, Graph: wf.Graph, Check: check, CreatedBy: r.user.ID}
	if sn := s(in, "startNode"); sn != "" {
		n := wf.Graph.Node(sn)
		if n == nil {
			return nil, wf.Graph.NoStep(sn)
		}
		ex.StartNode = n.ID
	}
	decided, err := decisions(r.a.eng.Registry(), wf.Graph, in["answers"])
	if err != nil {
		return nil, err
	}
	start := r.a.eng.StartOf(ex)
	var notes []string
	if td, ok := in["triggerData"].(map[string]any); ok && len(td) > 0 {
		var note string
		if ex.TriggerData, note = triggerData(start, td); note != "" {
			notes = append(notes, note)
		}
	}
	risk, risky := riskOf(r.a.eng.Registry(), wf.Graph)
	needApproval := risk == nodes.RiskDestructive || (risk == nodes.RiskWrite && r.opts.Mode != domain.AgentAuto)
	told := toldAnswers(decided)
	if needApproval && !check { // a check run changes nothing
		names := make([]string, 0, len(risky))
		for _, a := range risky {
			names = append(names, fmt.Sprintf("%s (%s: %s)", a.Step, a.Kind, a.Risk))
		}
		ask := map[string]any{"risk": risk, "nodes": names, "acts": risky,
			"summary": "The agent wants to run the workflow. These nodes have real side effects."}
		if len(told) > 0 { // nobody else is asked at these steps
			ask["answers"] = told
		}
		ans, err := r.ask("run", ask)
		if err != nil {
			return nil, err
		}
		if !ans.Approved {
			r.did.testRefused()
			msg := "The user did not allow this test run."
			if ans.Message != "" {
				msg += " Their feedback: " + ans.Message
			}
			return nil, errors.New(msg)
		}
	}
	details := map[string]any{"startNode": ex.StartNode, "check": check}
	if len(told) > 0 {
		details["answers"] = told
	}
	_ = r.a.store.Audit(r.ctx, domain.AuditEvent{WorkspaceID: r.wsID, UserID: r.user.ID, Actor: domain.ActorAgent,
		Action: "execution.start", Target: wf.ID, TargetName: wf.Name, WorkflowID: wf.ID, ProjectID: wf.ProjectID, ExecutionID: ex.ID,
		Via: "assistant", Details: details})
	if r.pausedTest != "" { // a test left waiting gives way to the next one
		r.a.eng.Cancel(r.pausedTest)
		r.pausedTest = ""
	}

	respond := ""
	var answered <-chan nodes.HTTPResponse
	if start != nil && start.Type == "trigger.webhook" && !check {
		if respond = core.RespondOf(wf.Graph, *start); respond == core.RespondStep {
			ch, forget := r.a.eng.ExpectResponse(ex.ID)
			defer forget()
			answered = ch
		}
	}
	if len(decided) > 0 {
		r.a.eng.Decide(ex.ID, decided)
	}
	defer r.notingTables(wf.Graph)()
	if err := r.a.eng.SubmitNow(r.ctx, ex); err != nil {
		return nil, err
	}
	r.a.bus.Publish(r.topic, "agent.execution", map[string]any{"executionId": ex.ID})
	ctx, cancel := context.WithTimeout(r.ctx, testWait)
	defer cancel()
	res, waits, err := r.a.eng.WaitOrPause(ctx, r.wsID, ex.ID, time.Minute)
	if errors.Is(err, context.DeadlineExceeded) && r.ctx.Err() == nil {
		if res, err = r.a.eng.Execution(r.ctx, r.wsID, ex.ID); err == nil {
			notes = append(notes, "It is still running after 5 minutes; get_execution tells how it goes on.")
		}
	}
	if err != nil {
		return nil, err
	}
	r.did.tested(res)
	out := describeRun(res, wf.Graph)
	if len(waits) > 0 {
		r.pausedTest = ex.ID
		out["paused"], out["next"] = r.pauses(ex.ID, waits)
	}
	if start != nil && len(notes) > 0 {
		out["note"] = strings.Join(notes, " ")
	}
	if respond != "" {
		out["answer"] = answerOf(respond, answered, res, len(waits) > 0)
	}
	return out, nil
}

// notingTables looks, before a test, at the tables the turn made and those the
// workflow writes to that are not there yet; what it returns notes the rows
// each of them holds after it.
func (r *run) notingTables(g domain.Graph) func() {
	st, err := r.tables()
	if err != nil || r.did == nil {
		return func() {}
	}
	var own []string
	for _, t := range r.ownTables() {
		own = append(own, t.Name)
	}
	for _, n := range g.Nodes {
		name, _ := n.Params["table"].(string)
		if name = strings.TrimSpace(name); name == "" || n.Type != "table.insert" && n.Type != "table.upsert" {
			continue
		}
		if _, err := st.GetTable(r.ctx, r.wsID, name); err != nil {
			own = append(own, name)
		}
	}
	return func() {
		for _, name := range own {
			if t, err := st.GetTable(r.ctx, r.wsID, name); err == nil {
				r.did.madeTable(t.Name, t.Rows)
			}
		}
	}
}

// decisions reads how the pauses of a test end, by step.
func decisions(reg *nodes.Registry, g domain.Graph, raw any) (map[string]engine.Decision, error) {
	given, _ := raw.(map[string]any)
	if len(given) == 0 {
		return nil, nil
	}
	calls := false // the pause may be in a workflow this one calls
	var pauses []string
	for _, n := range g.Nodes {
		calls = calls || n.Type == "flow.call"
		if n.Type == "core.approval" || n.Type == "core.wait" {
			pauses = append(pauses, n.Name)
		}
	}
	out := map[string]engine.Decision{}
	for _, ref := range sortedKeys(given) {
		name, n := ref, g.Node(ref)
		if n == nil && !calls || n != nil && !slices.Contains(pauses, n.Name) {
			if len(pauses) == 0 {
				return nil, fmt.Errorf("answers: %q does not pause, and no other step of this workflow does", name)
			}
			return nil, fmt.Errorf("answers: %q is not a step that pauses; the ones that do: %s", name, strings.Join(pauses, ", "))
		}
		if n != nil {
			name = n.Name // it may have come as the id
		}
		approval := n != nil && n.Type == "core.approval"
		d := engine.Decision{}
		v := given[ref]
		m, isMap := v.(map[string]any)
		end := ending(v)
		if isMap {
			end, d.Data = ending(m["decision"]), maps.Clone(m)
		}
		switch _, isText := v.(string); {
		case end == "timeout", isText && end == "" && n != nil && !approval: // a date: whatever the word, the time passes
			d = engine.Decision{TimedOut: true}
		case end != "" && isMap:
			d.Data["decision"] = end
		case end != "":
			d.Data = map[string]any{"decision": end}
		case approval:
			return nil, fmt.Errorf(`answers: %q is an approval: "approved", "rejected" or "timeout", not %s`, name, preview(v))
		case isMap && !request(m):
			d.Data = map[string]any{"body": m}
		case isMap:
		default:
			return nil, fmt.Errorf(`answers: %q takes "approved", "rejected", "timeout" or what a call brings, such as {"body": {…}}`, name)
		}
		out[name] = d
	}
	return out, nil
}

// ending reads how a pause ends, in the words models and people use; "" when
// v says none of them.
func ending(v any) string {
	if yes, ok := v.(bool); ok {
		return map[bool]string{true: "approved", false: "rejected"}[yes]
	}
	word, _ := v.(string)
	word = strings.ToLower(strings.TrimSpace(word))
	if word == "timeout" {
		return word
	}
	for start, end := range map[string]string{"appro": "approved", "aprov": "approved",
		"rej": "rejected", "rech": "rejected", "recus": "rejected", "reprov": "rejected", "den": "rejected"} {
		if strings.HasPrefix(word, start) {
			return end
		}
	}
	return ""
}

// toldAnswers says how the pauses of a test end, for the person who allows it
// and for the record of what the assistant did.
func toldAnswers(decided map[string]engine.Decision) []map[string]string {
	list := make([]map[string]string, 0, len(decided))
	for _, step := range sortedKeys(decided) {
		answer, _ := decided[step].Data["decision"].(string)
		switch {
		case decided[step].TimedOut:
			answer = "timeout"
		case answer == "":
			answer = "call"
		}
		list = append(list, map[string]string{"step": step, "answer": answer})
	}
	return list
}

// request reports whether data has the shape a call brings.
func request(v map[string]any) bool {
	for _, k := range []string{"body", "query", "headers"} {
		if _, ok := v[k]; ok {
			return true
		}
	}
	return false
}

// triggerData gives a test the shape the trigger really receives: a test that
// passes with data no caller sends proves nothing.
func triggerData(start *domain.Node, td map[string]any) (map[string]any, string) {
	switch {
	case start == nil:
		return td, ""
	case start.Type == "trigger.webhook" && !request(td):
		return map[string]any{"body": td, "query": map[string]any{}, "headers": map[string]any{}, "method": method(start)},
			`triggerData was taken as the body of the request: the steps read it as {{ $json.body.… }}.`
	case start.Type == "trigger.webhook":
		full := map[string]any{"body": map[string]any{}, "query": map[string]any{}, "headers": map[string]any{}, "method": method(start)}
		for k, v := range td {
			full[k] = v
		}
		return full, ""
	case start.Type == "trigger.form":
		var names, strange, missing []string
		for _, f := range core.FormFrom(start.Params).Fields {
			names = append(names, f.Name)
			if _, given := td[f.Name]; !given && f.Required {
				missing = append(missing, f.Name)
			}
		}
		for _, k := range sortedKeys(td) {
			if !slices.Contains(names, k) && k != "submittedAt" {
				strange = append(strange, k)
			}
		}
		full := map[string]any{"submittedAt": time.Now().UTC().Format(time.RFC3339)}
		for k, v := range td {
			full[k] = v
		}
		var said []string
		if len(strange) > 0 {
			said = append(said, "has no field "+strings.Join(strange, ", "))
		}
		if len(missing) > 0 {
			said = append(said, "never comes without "+strings.Join(missing, ", "))
		}
		if len(said) == 0 {
			return full, ""
		}
		return full, "The form " + strings.Join(said, " and ") + " (its fields: " + strings.Join(names, ", ") + "): test with what it really sends."
	}
	return td, ""
}

func method(start *domain.Node) string {
	if m, _ := start.Params["method"].(string); m != "" && m != "ANY" {
		return m
	}
	return "POST"
}

// pauses tells where a test run waits, and what to do about it.
func (r *run) pauses(execID string, waits []engine.Wait) ([]map[string]any, string) {
	list := make([]map[string]any, 0, len(waits))
	example := map[string]any{}
	for _, w := range waits {
		p := map[string]any{"step": w.NodeName}
		switch w.Kind {
		case "approval":
			p["waitsFor"] = "a person to approve or reject"
			p["page"] = r.a.eng.Links(w.ExecutionID).Approval
			example[w.NodeName] = "approved"
		case "webhook":
			p["waitsFor"] = "a call to its address"
			p["address"] = r.a.eng.Links(w.ExecutionID).Resume
			example[w.NodeName] = map[string]any{"body": map[string]any{}}
		default:
			p["waitsFor"] = "a date"
			example[w.NodeName] = "timeout"
		}
		if w.Deadline != nil {
			p["until"] = w.Deadline.UTC().Format(time.RFC3339)
		}
		list = append(list, p)
	}
	b, _ := json.Marshal(example)
	return list, "This test is paused: the steps after it have not run, so they are not tested. Run again with answers " + string(b) +
		", and once more with each other way it can end. Only the person answers the real page."
}

// answerOf is what the caller of a webhook gets.
func answerOf(respond string, answered <-chan nodes.HTTPResponse, ex domain.Execution, paused bool) map[string]any {
	select {
	case a := <-answered: // a nil channel never gives one
		out := map[string]any{"status": a.Status}
		kind := a.Headers["Content-Type"]
		var body any
		switch {
		case len(a.Body) == 0:
		case json.Unmarshal(a.Body, &body) == nil:
			out["body"] = shorten(body, levels[0])
		default:
			out["type"], out["body"] = kind, clipText(string(a.Body), 1000)
		}
		if to := a.Headers["Location"]; to != "" {
			out["redirectsTo"] = to
		}
		return out
	default:
	}
	switch {
	case respond == core.RespondNow:
		return map[string]any{"status": 202, "body": map[string]any{"executionId": ex.ID},
			"note": `the caller gets this at once, before the steps run; for an answer of its own the workflow needs an "Answer the request" step (core.respond)`}
	case paused:
		return map[string]any{"note": `the caller is left waiting: after 2 minutes it gets 202 and never the answer. Answer it before the pause`}
	}
	status, body := engine.LastAnswer(ex)
	raw, _ := json.Marshal(body)
	var plain any
	_ = json.Unmarshal(raw, &plain)
	out := map[string]any{"status": status, "body": shorten(plain, levels[0])}
	if respond == core.RespondStep {
		out["note"] = `no "Answer the request" step was reached, so the caller got what the last step gave`
	}
	return out
}

// detail is how much of a run's data a model is shown.
type detail struct{ items, text, list int }

// From everything a run of a few steps gave to just the names of the fields:
// the first that fits is used, so no field is ever left out without a word.
var levels = []detail{{2, 400, 5}, {2, 160, 3}, {1, 160, 2}, {1, 60, 1}, {0, 0, 0}}

// runBudget is how much text the data of a run may take, in characters.
const runBudget = 14000

// describeRun tells a run to a model.
func describeRun(ex domain.Execution, g domain.Graph) map[string]any {
	var runs []map[string]any
	for _, lv := range levels {
		runs = make([]map[string]any, 0, len(ex.NodeRuns))
		for _, nr := range ex.NodeRuns {
			runs = append(runs, describeStep(nr, lv))
		}
		if b, _ := json.Marshal(runs); len(b) <= runBudget {
			break
		}
	}
	out := map[string]any{"executionId": ex.ID, "status": ex.Status, "nodes": runs}
	if ex.Check {
		out["check"], out["plan"] = true, domain.PlanOf(ex)
	}
	if ex.Error != "" {
		out["error"] = ex.Error
	}
	if not := notRun(ex, g); len(not) > 0 {
		out["notRun"] = not
	}
	return out
}

func describeStep(nr domain.NodeRun, lv detail) map[string]any {
	m := map[string]any{"node": nr.NodeName, "status": nr.Status}
	if nr.Status == domain.StatusSkipped {
		return m
	}
	if nr.FinishedAt != nil {
		m["ms"] = nr.DurationMs
	}
	if nr.Error != "" {
		m["error"] = nr.Error
		if len(nr.Input) > 0 { // what it failed on
			m["received"] = shorten(any(nr.Input[0]), detail{1, max(lv.text, 60), max(lv.list, 1)})
		}
	}
	counts, sample := map[string]int{}, map[string]any{}
	for port, items := range nr.Output {
		counts[port] = len(items)
		if len(items) == 0 {
			continue
		}
		if lv.items == 0 {
			sample[port] = map[string]any{"fields": fieldsOf(items)}
			continue
		}
		var show []any
		for _, it := range items[:min(len(items), lv.items)] {
			show = append(show, shorten(any(it), lv))
		}
		sample[port] = show
	}
	if len(counts) > 0 {
		m["items"] = counts
	}
	switch main, only := sample["main"]; {
	case only && len(sample) == 1:
		m["sample"] = main
	case len(sample) > 0:
		m["sample"] = sample
	}
	if n := len(nr.Logs); n > 0 && nr.Status != domain.StatusSkipped {
		var lines []string
		for _, l := range nr.Logs[max(0, n-8):] {
			lines = append(lines, clipText(l.Message, 200))
		}
		m["log"] = lines
	}
	return m
}

// notRun are the steps a run did not get to: skipped, or never reached.
func notRun(ex domain.Execution, g domain.Graph) []string {
	ran := map[string]bool{}
	for _, nr := range ex.NodeRuns {
		ran[nr.NodeID] = ran[nr.NodeID] || nr.Status != domain.StatusSkipped
	}
	var out []string
	for _, n := range g.Nodes {
		if !ran[n.ID] && !n.Disabled {
			out = append(out, n.Name)
		}
	}
	return out
}

func fieldsOf(items []domain.Item) []string {
	seen := map[string]any{}
	for _, it := range items {
		for k := range it {
			seen[k] = nil
		}
	}
	return sortedKeys(seen)
}

// shorten keeps every field of a value and cuts what is long in it: texts to
// a length, lists to their first elements, saying how much was left out.
func shorten(v any, lv detail) any { return shortenAt(v, lv, 0) }

func shortenAt(v any, lv detail, depth int) any {
	switch t := v.(type) {
	case string:
		return clipText(t, lv.text)
	case map[string]any:
		if depth >= 5 {
			return "{" + clipText(strings.Join(sortedKeys(t), ", "), 200) + "}"
		}
		out := make(map[string]any, len(t))
		for k, e := range t {
			out[k] = shortenAt(e, lv, depth+1)
		}
		return out
	case []any:
		out := make([]any, 0, lv.list+1)
		for _, e := range t[:min(len(t), lv.list)] {
			out = append(out, shortenAt(e, lv, depth+1))
		}
		if more := len(t) - len(out); more > 0 {
			out = append(out, fmt.Sprintf("… and %d more", more))
		}
		return out
	case nil, bool, float64, float32, int, int64, json.Number:
		return v
	default: // a step may give values of its own types
		raw, err := json.Marshal(v)
		var plain any
		if err != nil || json.Unmarshal(raw, &plain) != nil {
			return clipText(fmt.Sprint(v), lv.text)
		}
		return shortenAt(plain, lv, depth)
	}
}

// clipText cuts a text at a number of characters and says how long it was.
func clipText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	total := utf8.RuneCountInString(s)
	if total <= n {
		return s
	}
	return string([]rune(s)[:n]) + fmt.Sprintf("… (%d characters)", total)
}

func (r *run) getExecution(in map[string]any) (any, error) {
	ex, err := r.a.eng.Execution(r.ctx, r.wsID, s(in, "executionId"))
	if errors.Is(err, domain.ErrNotFound) {
		return nil, fmt.Errorf("no execution has the id %q; list_executions gives the ids", s(in, "executionId"))
	}
	if err != nil {
		return nil, err
	}
	want := s(in, "node")
	if want == "" || want == "*" {
		steps := make([]map[string]any, 0, len(ex.NodeRuns))
		for _, nr := range ex.NodeRuns {
			step := map[string]any{"node": nr.NodeName, "status": nr.Status}
			if nr.Error != "" {
				step["error"] = nr.Error
			}
			steps = append(steps, step)
		}
		out := map[string]any{"id": ex.ID, "status": ex.Status, "error": ex.Error, "steps": steps}
		if waits := r.a.eng.Waits(r.wsID, ex.ID); len(waits) > 0 {
			out["paused"], _ = r.pauses(ex.ID, waits)
		}
		return out, nil
	}
	n := ex.Graph.Node(want)
	for i := len(ex.NodeRuns) - 1; i >= 0; i-- { // the last time it ran, in a loop
		nr := ex.NodeRuns[i]
		if nr.NodeName != want && (n == nil || nr.NodeID != n.ID) {
			continue
		}
		some := func(items []domain.Item) []any {
			var out []any
			for _, it := range items[:min(len(items), 20)] {
				out = append(out, shorten(any(it), detail{20, 2000, 50}))
			}
			return out
		}
		outs := map[string]any{}
		for p, items := range nr.Output {
			outs[p] = some(items)
		}
		out := map[string]any{"node": nr.NodeName, "status": nr.Status, "error": nr.Error, "input": some(nr.Input), "output": outs}
		var lines []string
		for _, l := range nr.Logs[:min(len(nr.Logs), 50)] {
			lines = append(lines, clipText(l.Message, 500))
		}
		if len(lines) > 0 {
			out["log"] = lines
		}
		return out, nil
	}
	if n == nil {
		return nil, ex.Graph.NoStep(want)
	}
	return nil, fmt.Errorf("step %q did not run in this execution", n.Name)
}
