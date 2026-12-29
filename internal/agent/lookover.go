package agent

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/core"
	"capivaraflow/internal/scheduler"
	"capivaraflow/internal/userdata"
)

// A model ends a turn on its own story of it: "tested and working" of steps
// no test ran, "every Monday" of a schedule that fires each hour. Before the
// turn ends it gets the facts the platform is sure of, next to what was
// asked, and mends what does not match. The person sees only what comes of it.

// maxLooks is how many times one turn looks over its work: once against the
// request, and once more when something is known to be wrong still.
const maxLooks = 2

// turnWork is what a turn did. Its helpers (subagents) add to the same one.
type turnWork struct {
	mu     sync.Mutex
	flows  []*flowWork
	noTest bool             // the person did not allow a test
	asked  map[string]bool  // types of connection the person was asked for and did not give
	apps   []string         // ids of the apps saved
	infra  []kindName       // resources created or changed
	made   []kindName       // those created
	tables map[string]int64 // tables created, with the rows the tests have left in each
	looks  int
	told   map[string]bool // what an earlier look said is wrong
}

// flowWork is what a turn did with one workflow.
type flowWork struct {
	id     string
	before *domain.Graph        // as the turn found it; nil: it did not touch it
	ran    map[string]string    // step id -> how the step was set when a test ran it without an error
	passed map[string]string    // the same for steps a check run got to: they changed nothing
	none   map[string][2]string // steps that read a table and found no row, the last time they ran: how each was set, and what its log says
	failed string               // the step the last test failed at
	tests  int
}

type kindName struct{ kind, name string }

func (w *turnWork) flow(id string) *flowWork {
	for _, f := range w.flows {
		if f.id == id {
			return f
		}
	}
	f := &flowWork{id: id, ran: map[string]string{}, passed: map[string]string{}, none: map[string][2]string{}}
	w.flows = append(w.flows, f)
	return f
}

// changing notes a workflow as it was before the turn's first change.
func (w *turnWork) changing(wf domain.Workflow) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if f := w.flow(wf.ID); f.before == nil {
		was := wf.Graph.Clone()
		f.before = &was
	}
}

// graphBefore is a workflow as the turn found it, as text; "" when the turn
// did not change it.
func (w *turnWork) graphBefore(id string) string {
	if w == nil {
		return ""
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, f := range w.flows {
		if f.id == id && f.before != nil {
			b, _ := json.Marshal(f.before)
			return string(b)
		}
	}
	return ""
}

// tested notes what a test run proved.
func (w *turnWork) tested(ex domain.Execution) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	f := w.flow(ex.WorkflowID)
	f.tests++
	f.failed = ""
	for _, nr := range ex.NodeRuns {
		n := ex.Graph.Node(nr.NodeID)
		if n != nil && nr.Status == domain.StatusSuccess && n.Type == "table.query" && len(n.PinnedData) == 0 {
			delete(f.none, n.ID)
			for _, l := range nr.Logs {
				if strings.HasPrefix(l.Message, "0 of ") {
					f.none[n.ID] = [2]string{stepKey(*n), l.Message}
				}
			}
		}
		switch {
		case n == nil || nr.Status == domain.StatusSkipped:
		case nr.Status == domain.StatusError:
			delete(f.ran, n.ID)
			if !n.ContinueOnFail {
				f.failed = n.ID
			}
		case nr.Status == domain.StatusSuccess && nr.Check != "": // it said what it would do
			f.passed[n.ID] = stepKey(*n)
		case nr.Status == domain.StatusSuccess:
			f.ran[n.ID] = stepKey(*n)
		}
	}
}

func (w *turnWork) testRefused() {
	if w != nil {
		w.mu.Lock()
		w.noTest = true
		w.mu.Unlock()
	}
}

func (w *turnWork) refusedTest() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.noTest
}

// noConnection notes a connection the person was asked for and did not give.
func (w *turnWork) noConnection(typ string) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.asked == nil {
		w.asked = map[string]bool{}
	}
	w.asked[typ] = true
}

func (w *turnWork) askedFor(types []string) bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.ContainsFunc(types, func(t string) bool { return w.asked[t] })
}

func (w *turnWork) savedApp(id string) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !slices.Contains(w.apps, id) {
		w.apps = append(w.apps, id)
	}
}

func (w *turnWork) changedInfra(kind, name string, created bool) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	k := kindName{kind, name}
	if !slices.Contains(w.infra, k) {
		w.infra = append(w.infra, k)
	}
	if created {
		w.made = append(w.made, k)
	}
}

func (w *turnWork) madeInfra(kind, name string) bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Contains(w.made, kindName{kind, name})
}

// madeTable notes a table the turn made, with the rows its tests have left there.
func (w *turnWork) madeTable(name string, rows int64) {
	if w != nil {
		w.mu.Lock()
		if w.tables == nil {
			w.tables = map[string]int64{}
		}
		w.tables[name] = rows
		w.mu.Unlock()
	}
}

// ownTables are the tables the turn made that hold nothing but what its tests
// put there: not one with more rows than they left, and none once a workflow
// it changed is on, for what they hold may be real.
func (r *run) ownTables() []userdata.Table {
	w := r.did
	st, err := r.tables()
	if w == nil || err != nil {
		return nil
	}
	w.mu.Lock()
	tables, flows := maps.Clone(w.tables), slices.Clone(w.flows)
	w.mu.Unlock()
	for _, f := range flows {
		if wf, err := r.a.store.Workflow(r.ctx, r.wsID, f.id); err == nil && wf.Active {
			return nil
		}
	}
	var out []userdata.Table
	for _, name := range sortedKeys(tables) {
		if t, err := st.GetTable(r.ctx, r.wsID, name); err == nil && t.Rows <= tables[name] {
			out = append(out, t)
		}
	}
	return out
}

// stepKey is what a test of a step proves something about: its kind, its
// settings and its connection, not its name nor where it is.
func stepKey(n domain.Node) string {
	b, _ := json.Marshal([]any{n.Type, n.Params, n.Credential, n.Disabled, n.ContinueOnFail})
	return string(b)
}

// graphKey is what a workflow does: its steps and how they are connected.
func graphKey(g domain.Graph) string {
	var parts []string
	for _, n := range g.Nodes {
		parts = append(parts, n.ID+" "+n.Name+" "+stepKey(n))
	}
	for _, e := range g.Edges {
		parts = append(parts, e.Source+"."+e.SourcePort+">"+e.Target+"."+e.TargetPort)
	}
	slices.Sort(parts)
	return strings.Join(parts, "\n")
}

// findings are what a look over the work finds.
type findings struct{ facts, wrong []string }

func (f *findings) fact(format string, a ...any) {
	f.facts = append(f.facts, fmt.Sprintf(format, a...))
}
func (f *findings) bad(format string, a ...any) { f.wrong = append(f.wrong, fmt.Sprintf(format, a...)) }

// lookOver is what the turn is asked before it ends. small is a model that
// runs compact: it is asked only about what is known to be wrong.
func (r *run) lookOver(small bool) owed {
	if r.did == nil || r.sub != nil || r.opts.Mode == domain.AgentPlan || r.ctx.Err() != nil {
		return owed{}
	}
	w := r.did
	w.mu.Lock()
	flows, apps, resources, looks := slices.Clone(w.flows), slices.Clone(w.apps), slices.Clone(w.infra), w.looks
	w.mu.Unlock()
	if looks >= maxLooks {
		return owed{}
	}
	var f findings
	for _, one := range flows {
		var its findings
		if name := r.lookAtWorkflow(one, &its); len(flows) > 1 { // say which one each line is about
			for _, list := range [][]string{its.facts, its.wrong} {
				for i := range list {
					list[i] = fmt.Sprintf("workflow %q: %s", name, list[i])
				}
			}
		}
		f.facts, f.wrong = append(f.facts, its.facts...), append(f.wrong, its.wrong...)
	}
	r.lookAtTables(&f)
	r.lookAtApps(apps, &f)
	r.lookAtInfra(resources, &f)
	if len(f.facts)+len(f.wrong) == 0 {
		return owed{} // nothing was changed
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	news := slices.ContainsFunc(f.wrong, func(s string) bool { return !w.told[s] })
	if !news && (small || looks > 0) {
		return owed{}
	}
	w.looks++
	if w.told == nil {
		w.told = map[string]bool{}
	}
	for _, s := range f.wrong {
		w.told[s] = true
	}
	return owed{Ask: lookText(r.request, f), Look: true, Wrong: len(f.wrong) > 0}
}

func lookText(request string, f findings) string {
	var b strings.Builder
	b.WriteString("(From capivaraflow, not from the person, who does not see this.) Before you end, look over your work.")
	if request != "" {
		fmt.Fprintf(&b, "\nThe person's last message: “%s”", clip(request, 1500))
	}
	b.WriteString("\nWhat there is now:")
	for _, s := range f.facts {
		b.WriteString("\n- " + s)
	}
	if len(f.wrong) > 0 {
		b.WriteString("\nNot right yet:")
		for _, s := range f.wrong {
			b.WriteString("\n- " + s)
		}
	}
	b.WriteString("\nGo through what they asked in this conversation piece by piece (who, when, which data, their own words, what happens in each case) and compare it with these facts, not with what you remember. Use the tools to fix what is missing, different or listed as not right, and test it; then write your final message again, saying only what is true. What only the person can do, or what cannot be done, goes in that message. If every piece is already there, answer just: OK")
	return b.String()
}

// lookAtWorkflow tells when a workflow runs, who gets which answer and what
// the tests of this turn did not run. It returns the workflow's name.
func (r *run) lookAtWorkflow(w *flowWork, f *findings) string {
	if w.before == nil {
		return ""
	}
	wf, err := r.a.store.Workflow(r.ctx, r.wsID, w.id)
	if err != nil {
		return ""
	}
	if len(wf.Graph.Nodes) == 0 {
		f.bad("the workflow %q is empty: nothing was built in it", wf.Name)
		return wf.Name
	}
	if graphKey(*w.before) == graphKey(wf.Graph) {
		return wf.Name
	}
	g, reg := wf.Graph, r.a.eng.Registry()
	var names []string
	for _, n := range g.Nodes {
		names = append(names, fmt.Sprintf("%q (%s)", n.Name, n.Type))
	}
	f.fact("the workflow %q: %s", wf.Name, strings.Join(names, ", "))
	starts := false
	for _, n := range g.Nodes {
		if node, ok := reg.Get(n.Type); ok && node.Descriptor().Kind == nodes.KindTrigger && !n.Disabled {
			starts = true
			r.startOf(g, n, node.Descriptor(), f)
		}
	}
	switch {
	case !starts:
		f.bad("nothing starts it: it has no trigger")
	case wf.PublishedVersionID == nil:
		f.fact("it is a draft: nothing of this happens by itself until the person publishes and activates it")
	default:
		f.fact("the version that runs is still the one published before: the person publishes this one")
	}
	for _, n := range g.Nodes {
		if n.Type == "core.approval" && !n.Disabled {
			for _, port := range []string{"rejected", "timeout"} {
				if !slices.ContainsFunc(g.Outgoing(n.ID), func(e domain.Edge) bool { return e.SourcePort == port }) {
					f.fact("%q: nothing happens when it ends as %s", n.Name, port)
				}
			}
		}
	}
	f.wrong = append(f.wrong, r.unfinished(g)...)
	for _, l := range unexpected(g) {
		f.fact("%s", l)
	}
	f.wrong = append(f.wrong, r.nameless(g)...)
	idle := map[string]bool{} // steps that cannot work before the person gives a connection
	for _, l := range r.unconnected(g) {
		if idle[l.step.ID] = true; l.asked {
			f.fact("%s", l)
		} else {
			f.bad("%s", l)
		}
	}
	for grew := true; grew; { // and what comes after them
		grew = false
		for _, e := range g.Edges {
			if idle[e.Source] && !idle[e.Target] {
				idle[e.Target], grew = true, true
			}
		}
	}
	var never, passed []string
	for _, n := range g.Nodes {
		node, ok := reg.Get(n.Type)
		if !ok || node.Descriptor().Kind == nodes.KindTrigger || n.Disabled || idle[n.ID] || w.ran[n.ID] == stepKey(n) {
			continue
		}
		if name := fmt.Sprintf("%q", n.Name); w.passed[n.ID] == stepKey(n) {
			passed = append(passed, name)
		} else {
			never = append(never, name)
		}
	}
	for _, n := range g.Nodes {
		none, empty := w.none[n.ID]
		switch {
		case !empty || none[0] != stepKey(n) || n.Disabled:
		case strings.HasSuffix(none[1], "no row can be all of that"):
			f.bad("%q can find nothing as it is set: %s. Correct its conditions, for any day it may run", n.Name, none[1])
		case slices.ContainsFunc([]string{"<", ">", "≤", "≥"}, func(sign string) bool { return strings.Contains(none[1], " "+sign+" ") }):
			f.fact("%q found no row when it last ran by itself: %s", n.Name, none[1])
		}
	}
	if len(passed) > 0 {
		f.fact("only a check run got to %s: nothing was sent or changed there, so do not say that it was", strings.Join(passed, ", "))
	}
	const how = "run_workflow with the triggerData or the answers that lead there; check: true when a step would send or change something outside"
	switch {
	case len(never) == 0:
		f.fact("the tests of this turn ran every other step as it is now")
	case r.did.refusedTest():
		f.fact("not tested as they are now: %s; the person did not allow a test run", strings.Join(never, ", "))
	case w.tests == 0:
		f.bad("nothing was tested in this turn (%s)", how)
	default:
		f.bad("no test of this turn ran these steps as they are now: %s (%s)", strings.Join(never, ", "), how)
		if n := g.Node(w.failed); n != nil && !idle[n.ID] {
			f.bad("the last test failed at %q", n.Name)
		}
	}
	return wf.Name
}

// startOf tells what starts a workflow, in the words of who uses it.
func (r *run) startOf(g domain.Graph, n domain.Node, d nodes.Descriptor, f *findings) {
	path := func(k string) string {
		s, _ := n.Params[k].(string)
		return strings.Trim(strings.TrimSpace(s), "/")
	}
	switch n.Type {
	case "trigger.manual":
		f.fact("it starts only when somebody clicks Run")
	case "trigger.called":
		f.fact("it starts when another workflow, or a form or button of an app, calls it")
	case "trigger.schedule":
		runs, err := scheduler.NextRuns(n.Params, time.Now(), 3)
		if err != nil {
			f.bad("%q: its schedule is not valid: %v", n.Name, err)
			return
		}
		if n.Params["mode"] != "cron" {
			f.fact("it starts every %v minutes, day and night", orElse(n.Params["minutes"], 60))
			return
		}
		var at []string
		for _, t := range runs {
			at = append(at, t.Format("Monday 2 January 2006 at 15:04"))
		}
		zone, _ := n.Params["timezone"].(string)
		if zone == "" {
			zone = "the server's clock, as it has no timezone"
			if loc, known := r.zone(); known && len(runs) > 0 && runs[0].Format("-0700") != runs[0].In(loc).Format("-0700") {
				f.bad("%q has no timezone, so its hours are not the user's: set timezone to %s", n.Name, loc)
			}
		}
		f.fact("it starts on %s, and so on (%s)", strings.Join(at, ", then on "), zone)
	case "trigger.webhook":
		gets := map[string]string{core.RespondNow: "202 at once, before the steps run", core.RespondLast: "what the last step gives",
			core.RespondStep: "what its answer step gives"}[core.RespondOf(g, n)]
		f.fact("it starts when a program calls %s %s, which gets %s", method(&n), r.a.link("/webhook/"+path("path")), gets)
	case "trigger.form":
		form := core.FormFrom(n.Params)
		var fields []string
		for _, x := range form.Fields {
			text := x.Label + " (" + x.Type
			if len(x.Options) > 0 {
				text += ": " + strings.Join(x.Options, ", ")
			}
			if !x.Required {
				text += ", may be left empty"
			}
			fields = append(fields, text+")")
		}
		f.fact("it starts when anyone sends the form at %s, which asks: %s", r.a.link("/form/"+path("path")), strings.Join(fields, "; "))
	default:
		f.fact("it starts with %q (%s)", n.Name, d.DisplayName)
	}
}

func orElse(v, d any) any {
	if v == nil {
		return d
	}
	return v
}

// lookAtTables tells what the tests left in the tables the turn made: a person
// who opens one finds made-up orders among their own.
func (r *run) lookAtTables(f *findings) {
	for _, t := range r.ownTables() {
		if t.Rows > 0 {
			f.fact("the table %s, made in this turn, holds rows that your tests put there (%d). Made-up ones go before you end: edit_table with empty. Those the person wants in it stay, such as the entries of a real feed", t.Name, t.Rows)
		}
	}
}

// lookAtApps tells who opens the apps saved and what is wrong in them.
func (r *run) lookAtApps(apps []string, f *findings) {
	for _, id := range apps {
		a, err := r.a.store.App(r.ctx, r.wsID, id)
		if err != nil {
			continue
		}
		var pages []string
		for _, p := range a.Pages {
			pages = append(pages, fmt.Sprintf("%q", p.Title))
		}
		f.fact("the app %q at %s, with the pages %s: %s", a.Name, r.a.link("/apps/"+a.ID), strings.Join(pages, ", "), whoOpens(a.Access))
		for _, s := range r.opensEmpty(a) {
			f.fact("the app %q: %s", a.Name, s)
		}
		notes := append(domain.AppNotes(a), r.appTrouble(a)...)
		if half := r.halfSite(a); half != "" {
			notes = []string{half}
		}
		for _, s := range notes {
			f.bad("the app %q: %s", a.Name, s)
		}
	}
}

// lookAtInfra tells the state of the infrastructure changed.
func (r *run) lookAtInfra(resources []kindName, f *findings) {
	if r.a.infra == nil {
		return
	}
	for _, k := range resources {
		o, err := r.a.infra.Get(r.ctx, r.wsID, k.kind, k.name)
		if err != nil || o.Status == nil {
			continue
		}
		switch o.Status.State {
		case "failed":
			f.bad("%s %s is not working: get_infra says why", k.kind, k.name)
		case "progressing":
			f.fact("%s %s is still starting", k.kind, k.name)
		default:
			f.fact("%s %s: %s", k.kind, k.name, o.Status.State)
		}
	}
}
