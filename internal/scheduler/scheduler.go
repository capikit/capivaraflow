// Package scheduler activates triggers of published workflows: cron
// schedules and webhook routes. It rebuilds its tables when workflows are
// published, activated or deleted.
package scheduler

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/core"
	"capivaraflow/internal/store"
	"capivaraflow/internal/wallcron"
)

// Store is what the scheduler reads.
type Store interface {
	ActiveWorkflows(ctx context.Context) ([]store.ActiveWorkflow, error)
	TriggerState(ctx context.Context, workflowID, nodeID string) (map[string]any, error)
	SaveTriggerState(ctx context.Context, workflowID, nodeID string, state map[string]any) error
	FailureStreak(ctx context.Context, workflowID, versionID, startNode string) (store.Failing, error)
}

// Submitter queues executions.
type Submitter interface {
	Submit(ctx context.Context, ex *domain.Execution) error
}

// Webhook is a registered production webhook route.
type Webhook struct {
	WorkspaceID string
	WorkflowID  string
	VersionID   string
	NodeID      string
	Method      string
	Respond     string
	Secret      string
	Graph       domain.Graph
	// Git is set for a "when the code changes" trigger: the request is an
	// event of a git host, proved with Secret the host's own way.
	Git *GitHook
}

// GitHook is what a git trigger listens for.
type GitHook struct {
	Provider string
	Events   []string
	Branches []string
}

// GitHookOf reads a trigger.git step's settings.
func GitHookOf(params map[string]any) *GitHook {
	g := &GitHook{Provider: param(params, "provider", "github")}
	if list, ok := params["events"].([]any); ok {
		for _, e := range list {
			if s, ok := e.(string); ok && s != "" {
				g.Events = append(g.Events, s)
			}
		}
	} else if s := param(params, "events", ""); s != "" && s != "all" {
		g.Events = strings.Split(s, ",")
	}
	for _, b := range strings.FieldsFunc(param(params, "branches", ""), func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
		g.Branches = append(g.Branches, b)
	}
	return g
}

// Scheduler owns the cron runner and the webhook table.
type Scheduler struct {
	store Store
	sub   Submitter
	log   *slog.Logger
	// reading is held while the triggers are read again. Without it, of two
	// workflows published close to each other, the reading that began first
	// could end last and leave the other one out.
	reading sync.Mutex
	mu      sync.RWMutex
	cron    *wallcron.Cron
	hooks   map[string]Webhook    // path -> route
	mods    map[string]ModuleHook // "<workflow id>" and "<workflow id>/<node id>" -> module trigger
	forms   map[string]Form       // path -> hosted form
	jobs    int
	polls   sync.Map // workflow/node -> polling now
	// anchors: workflow/node/interval -> when that interval started counting.
	anchors sync.Map
	// Secrets reads a connection's values, for triggers that sign in
	// somewhere to look for news (a mailbox, a bot's messages).
	Secrets func(ctx context.Context, workspaceID, credentialID string) (map[string]any, error)
	// IsHook reports whether a step type is a trigger that listens at
	// /hooks/m/<workflow id> (a module's trigger, nodes.HookTrigger).
	IsHook func(typ string) bool
	// Poller finds the trigger that asks its service for news (a module's,
	// nodes.PollTrigger), or nil.
	Poller func(typ string) nodes.PollTrigger
	// Paused leaves out what starts a workflow by itself (its schedules, and
	// the steps that look for news); calls and forms are answered.
	Paused bool
	// asks: the active workflows with such a trigger, by step type.
	asks map[string]map[string]bool
	// timed: the schedules of each active workflow.
	timed map[string][]timed
	// asking: the steps of each active workflow that look for news, and
	// checks: how those that fail are failing (store.Failing).
	asking map[string][]string
	checks sync.Map
}

// ModuleHook is an active workflow that starts from a module trigger's
// public address.
type ModuleHook struct {
	WorkspaceID string
	WorkflowID  string
	VersionID   string
	NodeID      string
	Type        string
	Params      map[string]any
	Credential  string
	Graph       domain.Graph
}

// New creates a scheduler.
func New(st Store, sub Submitter, log *slog.Logger) *Scheduler {
	return &Scheduler{store: st, sub: sub, log: log, hooks: map[string]Webhook{}, forms: map[string]Form{}, mods: map[string]ModuleHook{}}
}

// Start loads triggers.
func (s *Scheduler) Start(ctx context.Context) error {
	if err := s.Reload(ctx); err != nil {
		return err
	}
	go func() {
		<-ctx.Done()
		s.mu.Lock()
		if s.cron != nil {
			s.cron.Stop()
		}
		s.mu.Unlock()
	}()
	return nil
}

// NormalizePath trims slashes from a webhook path.
func NormalizePath(p string) string { return strings.Trim(strings.TrimSpace(p), "/") }

// Address is where the outside reaches a trigger. Forms have their addresses;
// webhooks and the events of git hosts share theirs.
type Address struct {
	Form bool
	Path string
}

// AddressOf is the address of a step (false: it has none).
func AddressOf(n domain.Node) (Address, bool) {
	if n.Disabled || n.Type != "trigger.form" && n.Type != "trigger.webhook" && n.Type != "trigger.git" {
		return Address{}, false
	}
	path, _ := n.Params["path"].(string)
	a := Address{Form: n.Type == "trigger.form", Path: NormalizePath(path)}
	return a, a.Path != ""
}

// Reload rebuilds cron jobs and webhook routes from active workflows. Once it
// returns, what was published before it began is what runs.
func (s *Scheduler) Reload(ctx context.Context) error {
	s.reading.Lock()
	defer s.reading.Unlock()
	active, err := s.store.ActiveWorkflows(ctx)
	if err != nil {
		return err
	}
	c := wallcron.New()
	hooks := map[string]Webhook{}
	forms := map[string]Form{}
	mods := map[string]ModuleHook{}
	asks := map[string]map[string]bool{}
	schedules := map[string][]timed{}
	asking := map[string][]string{}
	jobs := 0
	for _, aw := range active {
		for _, n := range aw.Version.Graph.Nodes {
			if n.Disabled {
				continue
			}
			if s.IsHook != nil && s.IsHook(n.Type) {
				h := ModuleHook{WorkspaceID: aw.Workflow.WorkspaceID, WorkflowID: aw.Workflow.ID, VersionID: aw.Version.ID,
					NodeID: n.ID, Type: n.Type, Params: n.Params, Credential: n.Credential, Graph: aw.Version.Graph}
				// The workflow's address is its first module trigger's; each
				// one also answers at <workflow id>/<node id>.
				if _, taken := mods[aw.Workflow.ID]; !taken {
					mods[aw.Workflow.ID] = h
				}
				mods[aw.Workflow.ID+"/"+n.ID] = h
				continue
			}
			news := s.Poller != nil && s.Poller(n.Type) != nil
			if s.Paused && (news || n.Type == "trigger.schedule" || n.Type == "trigger.email" || n.Type == "trigger.feed") {
				continue
			}
			if news {
				aw, n := aw, n
				// Each check may wait for news (long polling), so the tick only
				// starts the next one: they arrive within a second or two.
				if _, err := c.AddFunc("@every 2s", func() { s.pollModule(aw, n) }); err != nil {
					continue
				}
				if asks[n.Type] == nil {
					asks[n.Type] = map[string]bool{}
				}
				asks[n.Type][aw.Workflow.ID] = true
				asking[aw.Workflow.ID] = append(asking[aw.Workflow.ID], n.ID)
				jobs++
				continue
			}
			switch n.Type {
			case "trigger.schedule":
				spec, err := cronSpec(n.Params)
				if err != nil {
					s.log.Warn("invalid schedule", "workflow", aw.Workflow.ID, "node", n.Name, "error", err)
					continue
				}
				aw, n := aw, n
				var when cron.Schedule
				if d, ok := everySpec(spec); ok {
					// An interval counts from when the schedule was first seen,
					// not from this reload, so publishing another workflow or
					// restarting the server does not push it back.
					when = every{from: s.anchor(ctx, aw.Workflow.ID, n.ID, d, true), d: d}
				} else if when, err = domain.ParseSchedule(spec); err != nil {
					s.log.Warn("invalid schedule", "workflow", aw.Workflow.ID, "spec", spec, "error", err)
					continue
				}
				c.Schedule(when, cron.FuncJob(func() { s.fire(aw, n.ID) }))
				schedules[aw.Workflow.ID] = append(schedules[aw.Workflow.ID], timed{versionID: aw.Version.ID, nodeID: n.ID, when: when})
				jobs++
			case "trigger.webhook":
				a, ok := AddressOf(n)
				path := a.Path
				if !ok {
					continue
				}
				if _, dup := hooks[path]; dup { // published before that was refused
					s.log.Warn("duplicate webhook path ignored", "path", path, "workflow", aw.Workflow.ID)
					continue
				}
				hooks[path] = Webhook{WorkspaceID: aw.Workflow.WorkspaceID, WorkflowID: aw.Workflow.ID, VersionID: aw.Version.ID,
					NodeID: n.ID, Method: param(n.Params, "method", "POST"), Respond: core.RespondOf(aw.Version.Graph, n),
					Secret: param(n.Params, "secret", ""), Graph: aw.Version.Graph}
			case "trigger.git":
				a, ok := AddressOf(n)
				path := a.Path
				if !ok {
					continue
				}
				if _, dup := hooks[path]; dup { // published before that was refused
					s.log.Warn("duplicate webhook path ignored", "path", path, "workflow", aw.Workflow.ID)
					continue
				}
				hooks[path] = Webhook{WorkspaceID: aw.Workflow.WorkspaceID, WorkflowID: aw.Workflow.ID, VersionID: aw.Version.ID,
					NodeID: n.ID, Method: "POST", Respond: core.RespondNow, Secret: param(n.Params, "secret", ""),
					Graph: aw.Version.Graph, Git: GitHookOf(n.Params)}
			case "trigger.form":
				a, ok := AddressOf(n)
				path := a.Path
				if !ok {
					continue
				}
				if _, dup := forms[path]; dup {
					s.log.Warn("duplicate form path ignored", "path", path, "workflow", aw.Workflow.ID)
					continue
				}
				forms[path] = Form{WorkspaceID: aw.Workflow.WorkspaceID, WorkflowID: aw.Workflow.ID, VersionID: aw.Version.ID,
					NodeID: n.ID, Params: n.Params, Graph: aw.Version.Graph}
			case "trigger.email":
				minutes := numParam(n.Params, "minutes", 2)
				if minutes < 1 {
					minutes = 1
				}
				aw, n := aw, n
				d := time.Duration(int(minutes)) * time.Minute
				c.Schedule(every{from: s.anchor(ctx, aw.Workflow.ID, n.ID, d, false), d: d}, cron.FuncJob(func() { s.pollEmail(aw, n) }))
				asking[aw.Workflow.ID] = append(asking[aw.Workflow.ID], n.ID)
				go s.pollEmail(aw, n) // note where the folder is now, without waiting a whole interval
				jobs++
			case "trigger.feed":
				minutes := numParam(n.Params, "minutes", 15)
				if minutes < 1 {
					minutes = 1
				}
				aw, n := aw, n
				d := time.Duration(int(minutes)) * time.Minute
				c.Schedule(every{from: s.anchor(ctx, aw.Workflow.ID, n.ID, d, false), d: d}, cron.FuncJob(func() { s.pollFeed(aw, n) }))
				asking[aw.Workflow.ID] = append(asking[aw.Workflow.ID], n.ID)
				jobs++
			}
		}
	}
	c.Start()
	s.mu.Lock()
	old := s.cron
	s.cron, s.hooks, s.forms, s.jobs, s.mods, s.asks, s.timed, s.asking = c, hooks, forms, jobs, mods, asks, schedules, asking
	s.mu.Unlock()
	if old != nil {
		old.Stop()
	}
	s.log.Info("triggers loaded", "schedules", jobs, "webhooks", len(hooks), "forms", len(forms), "moduleHooks", countWorkflows(mods))
	return nil
}

// Webhook looks up a production webhook route.
func (s *Scheduler) Webhook(path string) (Webhook, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	h, ok := s.hooks[NormalizePath(path)]
	return h, ok
}

// ModuleHook looks up the module trigger listening at /hooks/m/<key>, where
// key is a workflow id, or a workflow id and a step id.
func (s *Scheduler) ModuleHook(key string) (ModuleHook, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	h, ok := s.mods[NormalizePath(key)]
	return h, ok
}

// HooksInUse counts the active workflows that start with one of these
// module trigger types.
func (s *Scheduler) HooksInUse(types []string) int {
	want := map[string]bool{}
	for _, t := range types {
		want[t] = true
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	wfs := map[string]bool{}
	for _, h := range s.mods {
		if want[h.Type] {
			wfs[h.WorkflowID] = true
		}
	}
	for t := range want {
		for id := range s.asks[t] {
			wfs[id] = true
		}
	}
	return len(wfs)
}

func (s *Scheduler) fire(aw store.ActiveWorkflow, nodeID string) {
	now := time.Now().UTC()
	vid := aw.Version.ID
	if from := s.tryFrom(context.Background(), aw.Workflow.ID, vid, nodeID); now.Before(from) {
		s.log.Debug("schedule waits: its last runs failed", "workflow", aw.Workflow.ID, "from", from)
		return
	}
	ex := &domain.Execution{WorkspaceID: aw.Workflow.WorkspaceID, WorkflowID: aw.Workflow.ID, VersionID: &vid,
		Mode: domain.ModeSchedule, Graph: aw.Version.Graph, StartNode: nodeID,
		TriggerData: core.ScheduleItem(time.Now(), zoneOf(aw.Version.Graph, nodeID))}
	if err := s.sub.Submit(context.Background(), ex); err != nil {
		s.log.Error("scheduled execution failed to queue", "workflow", aw.Workflow.ID, "error", err)
	}
}

// zoneOf is the time zone a schedule's trigger is set to ("" for none).
func zoneOf(g domain.Graph, nodeID string) string {
	if n := g.Node(nodeID); n != nil {
		return param(n.Params, "timezone", "")
	}
	return ""
}

func param(p map[string]any, k, def string) string {
	if v, ok := p[k].(string); ok && v != "" {
		return v
	}
	return def
}

// cronSpec converts schedule params into a robfig/cron spec.
func cronSpec(p map[string]any) (string, error) {
	tz := param(p, "timezone", "")
	prefix := ""
	if tz != "" {
		if _, err := time.LoadLocation(tz); err != nil {
			return "", fmt.Errorf("unknown timezone %q", tz)
		}
		prefix = "CRON_TZ=" + tz + " "
	}
	if param(p, "mode", "interval") == "cron" {
		expr := strings.TrimSpace(param(p, "cron", ""))
		if expr == "" {
			return "", fmt.Errorf("cron expression is empty")
		}
		if _, err := domain.ParseSchedule(expr); err != nil {
			return "", err
		}
		return prefix + expr, nil
	}
	minutes := 60.0
	switch v := p["minutes"].(type) {
	case float64:
		minutes = v
	case int64:
		minutes = float64(v)
	case string:
		fmt.Sscan(v, &minutes)
	}
	if minutes < 1 {
		minutes = 1
	}
	return fmt.Sprintf("@every %dm", int(minutes)), nil
}

// NextRuns are the next n times a schedule with these settings (those of a
// trigger.schedule) comes after now, on the clock of its time zone; an
// interval counts from now.
func NextRuns(params map[string]any, now time.Time, n int) ([]time.Time, error) {
	spec, err := cronSpec(params)
	if err != nil {
		return nil, err
	}
	when, err := domain.ParseSchedule(spec)
	if err != nil {
		return nil, err
	}
	if loc, err := time.LoadLocation(param(params, "timezone", "Local")); err == nil {
		now = now.In(loc)
	}
	var out []time.Time
	for t := when.Next(now); len(out) < n && !t.IsZero(); t = when.Next(t) {
		out = append(out, t.In(now.Location()))
	}
	return out, nil
}

// countWorkflows counts the workflows of the module trigger table (each
// also has an entry per step).
func countWorkflows(mods map[string]ModuleHook) int {
	n := 0
	for k := range mods {
		if !strings.Contains(k, "/") {
			n++
		}
	}
	return n
}
