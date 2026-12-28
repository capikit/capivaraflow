package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra"
	"capivaraflow/internal/infra/resource"
)

// Infra is what the assistant uses to see and change infrastructure
// (infra.Manager): the same verbs the API, capi and MCP use.
type Infra interface {
	List(ctx context.Context, ws, kind, project string) ([]resource.Object, error)
	Get(ctx context.Context, ws, kind, name string) (resource.Object, error)
	Create(ctx context.Context, ws string, obj resource.Object, opt infra.Opts) (infra.Outcome, error)
	Edit(ctx context.Context, ws, kind, name string, change resource.Object, opt infra.Opts) (infra.Outcome, error)
	Delete(ctx context.Context, ws, kind, name string, opt infra.Opts) (infra.Outcome, error)
	Apply(ctx context.Context, ws string, objs []resource.Object, opt infra.Opts) ([]infra.Outcome, error)
	Diff(ctx context.Context, ws string, objs []resource.Object) ([]infra.Outcome, error)
	Act(ctx context.Context, ws, kind, name, action string, args map[string]any, opt infra.Opts) (any, error)
}

// SetInfra gives the assistant the infrastructure tools.
func (a *Agent) SetInfra(i Infra) { a.infra = i }

func (r *run) infraOrErr() (Infra, error) {
	if r.a.infra == nil {
		return nil, errors.New("infrastructure is not available on this server")
	}
	return r.a.infra, nil
}

// infraKinds describes the kinds: fields and actions.
func (r *run) infraKinds(in map[string]any) (any, error) {
	if k := s(in, "kind"); k != "" {
		kind := resource.KindOf(k)
		if kind == nil {
			return nil, fmt.Errorf("unknown kind %q; one of %s", k, strings.Join(resource.KindNames(), ", "))
		}
		return kind, nil
	}
	return resource.Kinds(), nil
}

// InfraRow is a resource in a list: what it is and how it is.
func InfraRow(o resource.Object) map[string]any {
	row := map[string]any{"kind": o.Kind, "name": o.Name}
	if o.Project != "" {
		row["project"] = o.Project
	}
	if st := o.Status; st != nil {
		row["state"] = st.State
		if st.Summary != "" {
			row["summary"] = st.Summary
		}
		if st.Reason != "" {
			row["reason"] = st.Reason
			row["message"] = st.Message
		}
	}
	if m := o.Meta; m != nil {
		if m.Owner != "" {
			row["owner"] = m.Owner
		}
		if m.ManagedBy != nil {
			row["managedBy"] = m.ManagedBy.WorkflowName
		}
		if m.ReleasedFrom != "" {
			row["noOwner"] = "let go by the workflow " + m.ReleasedFrom
		}
	}
	return row
}

func (r *run) listInfra(in map[string]any) (any, error) {
	i, err := r.infraOrErr()
	if err != nil {
		return nil, err
	}
	kinds := resource.KindNames()
	if k := s(in, "kind"); k != "" {
		kinds = []string{k}
	}
	var rows []map[string]any
	for _, k := range kinds {
		list, err := i.List(r.ctx, r.wsID, k, "")
		if errors.Is(err, infra.ErrUnavailable) && len(kinds) > 1 {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, o := range list {
			rows = append(rows, InfraRow(o))
		}
	}
	return map[string]any{"resources": rows}, nil
}

func (r *run) getInfra(in map[string]any) (any, error) {
	i, err := r.infraOrErr()
	if err != nil {
		return nil, err
	}
	o, err := i.Get(r.ctx, r.wsID, s(in, "kind"), s(in, "name"))
	if err != nil {
		return nil, err
	}
	y, err := resource.EncodeYAML(o.Clean())
	if err != nil {
		return nil, err
	}
	return map[string]any{"yaml": string(y), "status": o.Status, "meta": o.Meta}, nil
}

// approveInfra asks the user before a change to running infrastructure. In
// auto mode only what loses something is asked about.
func (r *run) approveInfra(summary string, diff []string, loses bool) error {
	if r.opts.Mode == domain.AgentAuto && !loses {
		return nil
	}
	return r.approved("infra", map[string]any{"summary": summary, "diff": diff})
}

// approved asks the user to allow something and gives the model their no.
func (r *run) approved(kind string, about map[string]any) error {
	ans, err := r.ask(kind, about)
	if err != nil {
		return err
	}
	if !ans.Approved {
		msg := "The user did not allow this change."
		if ans.Message != "" {
			msg += " Their feedback: " + ans.Message
		}
		return errors.New(msg)
	}
	return nil
}

// approveSecrets asks about a change that touches secrets (gives
// containers their values, or writes one), whatever the mode, and takes
// only the yes of someone who may manage the workspace's secrets.
func (r *run) approveSecrets(summary string, diff, secrets []string) error {
	if len(secrets) > 0 {
		summary += ". Its containers will read the secret " + strings.Join(secrets, ", ")
	}
	ans, err := r.ask("infra", map[string]any{"diff": diff, "connections": secrets,
		"summary": summary + " (only an owner or admin of the workspace can approve this)"})
	if err != nil {
		return err
	}
	if !ans.Approved {
		msg := "The user did not allow this change."
		if ans.Message != "" {
			msg += " Their feedback: " + ans.Message
		}
		return errors.New(msg)
	}
	if !ans.ManagesConnections {
		return errors.New("The person who approved may not manage the workspace's secrets. " +
			"Tell the user an owner or admin of the workspace has to approve this change, and stop here.")
	}
	return nil
}

// infraCtx is where what the assistant creates goes: the project of the
// workflow being built, unless the file names another one.
func (r *run) infraCtx() context.Context {
	if p := r.flowProject(); p != "" {
		return infra.WithProject(r.ctx, p)
	}
	return r.ctx
}

// infraWrite checks a change with a dry run, shows it to the user (who
// approves) and makes it. A change that makes a container read a secret,
// or that writes a secret, is as sensitive as seeing the secret: the
// assistant may not decide it. It is always shown to a person, auto mode
// included, and only an owner or admin of the workspace can approve it.
func (r *run) infraWrite(touchesSecret bool, do func(ctx context.Context, opt infra.Opts) ([]infra.Outcome, error)) (any, error) {
	if err := r.blockedInPlan(); err != nil {
		return nil, err
	}
	// Even the dry run of a secret tells whether a guessed value matches
	// ("unchanged"): only a role that manages secrets gets that far.
	if touchesSecret && !r.managesSecrets() {
		return nil, errSecretRole
	}
	ctx := r.infraCtx()
	dry := infra.Opts{DryRun: true, UserID: r.user.ID}
	check, err := do(ctx, dry)
	var need *infra.SecretsNeeded
	if errors.As(err, &need) {
		ctx = infra.AllowSecrets(ctx)
		check, err = do(ctx, dry)
	}
	if err != nil {
		return nil, err
	}
	var diff, what []string
	changed, loses := false, false
	for _, o := range check {
		if o.Action == infra.ActUnchanged {
			continue
		}
		changed = true
		// What this turn made itself, a wrong try, it may take away again.
		loses = loses || o.Action == infra.ActDeleted && !r.did.madeInfra(o.Kind, o.Name)
		what = append(what, o.Action+" "+o.Kind+" "+o.Name)
		diff = append(diff, o.Action+" "+o.Kind+"/"+o.Name)
		for _, l := range strings.Split(strings.TrimRight(resource.FormatChanges(o.Changes), "\n"), "\n") {
			if l != "" {
				diff = append(diff, "  "+l)
			}
		}
	}
	if !changed {
		return map[string]any{"results": check, "note": "nothing to change"}, nil
	}
	summary := strings.Join(what, "; ")
	switch {
	case need != nil:
		err = r.approveSecrets(summary, diff, need.Secrets)
	case touchesSecret:
		ctx = infra.AllowSecrets(ctx)
		err = r.approveSecrets(summary, diff, nil)
	default:
		err = r.approveInfra(summary, diff, loses)
	}
	if err != nil {
		return nil, err
	}
	actx := domain.WithRevisionInfo(ctx, domain.RevisionInfo{Source: domain.RevisionAssistant, Actor: r.user.ID})
	out, err := do(actx, infra.Opts{UserID: r.user.ID})
	for _, o := range out {
		// A refused change comes back empty: there is nothing to record.
		if o.Kind != "" && o.Action != infra.ActUnchanged {
			if o.Action != infra.ActDeleted {
				r.did.changedInfra(o.Kind, o.Name, o.Action == infra.ActCreated)
			}
			_ = r.a.store.Audit(r.ctx, domain.AuditEvent{WorkspaceID: r.wsID, UserID: r.user.ID, Actor: domain.ActorAgent,
				Action: "infra." + o.Kind + "." + o.Action, Target: o.Name, TargetName: o.Name, Via: "assistant"})
		}
		if o.MadeSecret != "" {
			_ = r.a.store.Audit(r.ctx, domain.AuditEvent{WorkspaceID: r.wsID, UserID: r.user.ID, Actor: domain.ActorAgent,
				Action: "infra.secret." + infra.ActCreated, Target: o.MadeSecret, TargetName: o.MadeSecret, Via: "assistant"})
		}
	}
	if err != nil {
		return map[string]any{"results": out}, err
	}
	return map[string]any{"results": out}, nil
}

// objectsOf reads the "yaml" input (one or more documents).
func objectsOf(in map[string]any) ([]resource.Object, bool, error) {
	objs, err := resource.Decode([]byte(s(in, "yaml")))
	if err != nil {
		return nil, false, err
	}
	if len(objs) == 0 {
		return nil, false, errors.New("the yaml holds no resource")
	}
	secret := false
	for _, o := range objs {
		if k := resource.KindOf(o.Kind); k != nil && k.Name == "secret" {
			secret = true
		}
	}
	return objs, secret, nil
}

func (r *run) applyInfra(in map[string]any) (any, error) {
	i, err := r.infraOrErr()
	if err != nil {
		return nil, err
	}
	objs, secret, err := objectsOf(in)
	if err != nil {
		return nil, err
	}
	return r.infraWrite(secret, func(ctx context.Context, opt infra.Opts) ([]infra.Outcome, error) {
		return i.Apply(ctx, r.wsID, objs, opt)
	})
}

func (r *run) diffInfra(in map[string]any) (any, error) {
	i, err := r.infraOrErr()
	if err != nil {
		return nil, err
	}
	objs, secret, err := objectsOf(in)
	if err != nil {
		return nil, err
	}
	// As on the API: secrets are diffed only for a role that manages them
	// (a diff tells whether a guessed value matches).
	ctx := r.infraCtx()
	if r.managesSecrets() {
		ctx = infra.AllowSecrets(ctx)
	} else if secret {
		return nil, errSecretRole
	}
	out, err := i.Diff(ctx, r.wsID, objs)
	return map[string]any{"results": out}, err
}

// errSecretRole refuses a secret to a user whose role cannot change secrets.
var errSecretRole = errors.New("The user's role cannot change secrets, so secret documents cannot be diffed or applied for them. " +
	"Tell the user an owner or admin of the workspace has to do this, and stop here.")

// managesSecrets tells whether the user of this run has a role in the
// workspace that may manage its secrets (domain.ActManageCreds). A store
// that cannot tell the role is treated as "no".
func (r *run) managesSecrets() bool {
	st, ok := r.a.store.(interface {
		MemberRole(ctx context.Context, workspaceID, userID string) (domain.Role, error)
	})
	if !ok {
		return false
	}
	role, err := st.MemberRole(r.ctx, r.wsID, r.user.ID)
	return err == nil && role.Can(domain.ActManageCreds)
}

func (r *run) createInfra(in map[string]any) (any, error) {
	i, err := r.infraOrErr()
	if err != nil {
		return nil, err
	}
	objs, secret, err := objectsOf(in)
	if err != nil {
		return nil, err
	}
	if len(objs) != 1 {
		return nil, errors.New("create_infra makes one resource; apply_infra takes several")
	}
	return r.infraWrite(secret, func(ctx context.Context, opt infra.Opts) ([]infra.Outcome, error) {
		o, err := i.Create(ctx, r.wsID, objs[0], opt)
		return []infra.Outcome{o}, err
	})
}

func (r *run) editInfra(in map[string]any) (any, error) {
	i, err := r.infraOrErr()
	if err != nil {
		return nil, err
	}
	kind, name := s(in, "kind"), s(in, "name")
	change, err := resource.DecodeAs([]byte(s(in, "changes")), kind)
	if err != nil {
		return nil, err
	}
	if len(change) != 1 {
		return nil, errors.New("changes holds the fields to change, as YAML (copies: 3)")
	}
	k := resource.KindOf(kind)
	return r.infraWrite(k != nil && k.Name == "secret", func(ctx context.Context, opt infra.Opts) ([]infra.Outcome, error) {
		o, err := i.Edit(ctx, r.wsID, kind, name, change[0], opt)
		return []infra.Outcome{o}, err
	})
}

func (r *run) deleteInfra(in map[string]any) (any, error) {
	i, err := r.infraOrErr()
	if err != nil {
		return nil, err
	}
	kind, name := s(in, "kind"), s(in, "name")
	k := resource.KindOf(kind)
	return r.infraWrite(k != nil && k.Name == "secret", func(ctx context.Context, opt infra.Opts) ([]infra.Outcome, error) {
		o, err := i.Delete(ctx, r.wsID, kind, name, opt)
		return []infra.Outcome{o}, err
	})
}

// infraAction runs an action (logs, run, restart, request…). One that
// changes something is approved like any change.
func (r *run) infraAction(in map[string]any) (any, error) {
	i, err := r.infraOrErr()
	if err != nil {
		return nil, err
	}
	kind, name, action := s(in, "kind"), s(in, "name"), s(in, "action")
	k := resource.KindOf(kind)
	if k == nil {
		return nil, fmt.Errorf("unknown kind %q", kind)
	}
	a, ok := k.Action(action)
	if !ok {
		return i.Act(r.ctx, r.wsID, kind, name, action, nil, infra.Opts{})
	}
	switch a.Mode {
	case resource.ModeTerminal, resource.ModeTunnel:
		return nil, fmt.Errorf("%s needs a terminal or a local port; use the action request (HTTP from inside) or exec instead", a.Name)
	}
	args, _ := in["args"].(map[string]any)
	if !a.Write {
		return i.Act(r.ctx, r.wsID, kind, name, action, args, infra.Opts{UserID: r.user.ID})
	}
	// A dry run changes nothing, so it needs no approval.
	if dry, _ := in["dry_run"].(bool); dry {
		return i.Act(r.ctx, r.wsID, kind, name, action, args, infra.Opts{UserID: r.user.ID, DryRun: true})
	}
	if err := r.blockedInPlan(); err != nil {
		return nil, err
	}
	target := kind + " " + name
	if name == "" {
		target = "the " + kind + "s"
	}
	if err := r.approveInfra(fmt.Sprintf("%s %s %s", action, target, argsText(args)), nil, a.Loses()); err != nil {
		return nil, err
	}
	out, err := i.Act(r.ctx, r.wsID, kind, name, action, args, infra.Opts{UserID: r.user.ID})
	if err != nil {
		return nil, err
	}
	_ = r.a.store.Audit(r.ctx, domain.AuditEvent{WorkspaceID: r.wsID, UserID: r.user.ID, Actor: domain.ActorAgent,
		Action: "infra." + k.Name + "." + a.Name, Target: name, TargetName: name, Via: "assistant"})
	return out, nil
}

func argsText(args map[string]any) string {
	if len(args) == 0 {
		return ""
	}
	var parts []string
	for k, v := range args {
		t := fmt.Sprint(v)
		if len(t) > 80 {
			t = t[:80] + "…"
		}
		parts = append(parts, k+"="+t)
	}
	return "(" + strings.Join(parts, ", ") + ")"
}

// lineDiff lists the lines of after, each starting with "+ " when new,
// "- " for lines of before that are gone, or "  " when unchanged.
func lineDiff(before, after string) []string {
	a, b := splitLines(before), splitLines(after)
	// Longest common subsequence, from the end.
	lcs := make([][]int, len(a)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var out []string
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			out = append(out, "  "+a[i])
			i, j = i+1, j+1
		case i < len(a) && (j == len(b) || lcs[i+1][j] >= lcs[i][j+1]):
			out = append(out, "- "+a[i])
			i++
		default:
			out = append(out, "+ "+b[j])
			j++
		}
	}
	return out
}

func splitLines(s string) []string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func kindEnum() map[string]any {
	return map[string]any{"type": "string", "enum": resource.KindNames()}
}

// InfraGuide is how infrastructure YAML is written, for tool descriptions.
const InfraGuide = `A resource is flat YAML: kind, name, optional project and labels, then its fields. Example:
kind: container
name: api
image: ghcr.io/me/api:1.2
port: 8080
copies: 2
env:
  LOG_LEVEL: info
  DB_PASSWORD: {secret: db, key: password}
volumes: [/var/lib/app]
---
kind: domain
name: api.example.com
to: api
Other containers reach it at NAME:PORT; a domain leads people to it (to: the name of a container or an app, or {/: site, /api: api}); publish: 30432:5432 on the container opens a port of the server for programs that are not a browser. A volume given by path only is made with the container; volumes with a name, secrets, configs and networks are created first (they are never made by mistake). Changing copies or the image is changing that field.
Infrastructure a workflow owns is a step: infra.<kind> (infra.container, infra.domain, infra.volume…) whose "resource" setting is the YAML above without its kind. Publishing the workflow creates or updates it; what a removed step declared is never deleted: it stays as it is, with no owner, until delete_infra (or infra_action stop turns a container off); edit and delete by hand are refused for it. infra.action does an action during a run (restart a container after image.build). infra.apply applies files like the above from a volume (after git.fetch). attach hands an existing resource to a workflow, detach takes it back.`
