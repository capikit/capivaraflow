package core

import (
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

func passTrigger(c nodes.Context) (nodes.Result, error) {
	in := c.Input()
	if len(in) == 0 {
		in = []domain.Item{{}}
	}
	return nodes.Main(in), nil
}

// ScheduleItem is what a schedule hands to its run: the moment, on the clock
// of the schedule's own time zone, so that its day is the day it is there.
func ScheduleItem(now time.Time, timezone string) domain.Item {
	if timezone != "" {
		if loc, err := time.LoadLocation(timezone); err == nil {
			now = now.In(loc)
		}
	}
	return domain.Item{"timestamp": now.Format(time.RFC3339), "scheduledFor": now.Truncate(time.Minute).Format(time.RFC3339)}
}

// passSchedule hands on what the schedule wrote. A test, which no schedule
// started, gets the same fields.
func passSchedule(c nodes.Context) (nodes.Result, error) {
	in := c.Input()
	if len(in) == 0 || len(in[0]) == 0 {
		return nodes.Main([]domain.Item{ScheduleItem(time.Now(), rawString(c, "timezone"))}), nil
	}
	return nodes.Main(in), nil
}

func triggers() []nodes.Node {
	return []nodes.Node{
		define(nodes.Descriptor{
			Type: "trigger.manual", DisplayName: "Run manually", Category: "trigger", Icon: "play", Kind: nodes.KindTrigger,
			Description: "Starts the workflow when you click Run or when the agent tests it.",
			AgentHints:  "Use as the start node while building or for workflows that only run on demand. Outputs one empty item.",
		}, passTrigger),
		define(nodes.Descriptor{
			Type: "trigger.schedule", DisplayName: "On a schedule", Category: "trigger", Icon: "clock", Kind: nodes.KindTrigger,
			Description: "Runs the published workflow on a schedule (cron expression or fixed interval).",
			Params: []nodes.ParamSpec{
				{Name: "mode", Label: "Mode", Type: nodes.TOptions, Default: "interval", NoExpr: true, Options: []nodes.Option{
					{Value: "interval", Label: "Every X minutes"}, {Value: "cron", Label: "At set times"}}},
				{Name: "minutes", Label: "Every (minutes)", Type: nodes.TNumber, Default: 60, NoExpr: true, ShowIf: map[string][]string{"mode": {"interval"}}},
				{Name: "cron", Label: "Cron expression", Type: nodes.TString, Placeholder: "0 8 * * 1-5", NoExpr: true,
					Description: "Standard 5-field cron (minute hour day month weekday). As the day, L is the last one of the month (0 18 L * *) and LW the last from Monday to Friday, which may be a holiday (0 18 LW * *).", ShowIf: map[string][]string{"mode": {"cron"}}},
				{Name: "timezone", Label: "Timezone", Type: nodes.TString, Placeholder: "America/Sao_Paulo", NoExpr: true},
			},
			AgentHints: `Fires only for the published + active version. Output item: {"timestamp": ISO, "scheduledFor": ISO}. Example params: {"mode":"cron","cron":"0 8 * * *","timezone":"America/Sao_Paulo"}. After 3 failed runs in a row it waits longer between tries (5 minutes, doubling up to 1 hour) until a run works.`,
		}, passSchedule),
		define(nodes.Descriptor{
			Type: "trigger.webhook", DisplayName: "On webhook", Category: "trigger", Icon: "webhook", Kind: nodes.KindTrigger,
			Description: "Starts the workflow when an HTTP request hits /webhook/<path>.",
			Params: []nodes.ParamSpec{
				{Name: "path", Label: "Path", Type: nodes.TString, Required: true, Placeholder: "new-order", NoExpr: true},
				{Name: "method", Label: "HTTP method", Type: nodes.TOptions, Default: "POST", NoExpr: true, Options: []nodes.Option{
					{Value: "POST", Label: "POST"}, {Value: "GET", Label: "GET"}, {Value: "PUT", Label: "PUT"}, {Value: "ANY", Label: "Any"}}},
				{Name: "respond", Advanced: true, Label: "Respond", Type: nodes.TOptions, Default: RespondAuto, NoExpr: true,
					Description: "On its own, the call gets what an \"Answer the request\" step chooses, or 202 at once when the workflow has none.",
					Options: []nodes.Option{
						{Value: RespondAuto, Label: "On its own"},
						{Value: RespondNow, Label: "Immediately (202)"}, {Value: RespondLast, Label: "When the last step finishes, with its output"},
						{Value: RespondStep, Label: "With an \"Answer the request\" step"}}},
				{Name: "secret", Label: "Secret header value", Type: nodes.TString, NoExpr: true, Secret: true,
					Description: "When set, requests must send it in the X-Webhook-Secret header."},
			},
			AgentHints: `Production URL: /webhook/<path> (published + active). Test URL: /webhook-test/<path> (draft). Output item: {"body":..., "query":{...}, "headers":{...}, "method":"POST"}. Reference fields with {{ $json.body.field }}. ` +
				`To choose the answer, add a core.respond step (status, headers, JSON/text/HTML body or redirect): with respond "auto" (the default) the call waits for it, up to 2 minutes, and gets the last step's items when the run ends without one. ` +
				`With no such step the call gets 202 {"executionId"} at once. respond "lastNode" answers with the last step's items; "immediately" answers 202 even with a core.respond step, which then does nothing.`,
			Sample: map[string]any{"body": map[string]any{"name": "Ana Lima", "email": "ana@example.com"}, "query": map[string]any{}, "headers": map[string]any{}, "method": "POST"},
		}, passTrigger),
		define(nodes.Descriptor{
			Type: "trigger.git", DisplayName: "When the code changes", Category: "trigger", Icon: "git-branch", Kind: nodes.KindTrigger,
			Brand:       "git",
			BrandBy:     &nodes.BrandBy{Param: "provider", Values: map[string]string{"github": "github", "gitlab": "gitlab", "gitea": "gitea"}},
			Description: "Starts the workflow when a git host (GitHub, GitLab, Gitea or Forgejo) reports a push, a tag or a pull request.",
			Params: []nodes.ParamSpec{
				{Name: "provider", Label: "Git host", Type: nodes.TOptions, Default: "github", NoExpr: true, Options: []nodes.Option{
					{Value: "github", Label: "GitHub"}, {Value: "gitlab", Label: "GitLab"}, {Value: "gitea", Label: "Gitea or Forgejo"}}},
				{Name: "path", Label: "Path", Type: nodes.TString, Required: true, Placeholder: "shop-site", NoExpr: true,
					Description: "The host calls /webhook/<path> on this server. Set it there as the webhook address, with JSON as the content type."},
				{Name: "secret", Label: "Secret", Type: nodes.TString, Required: true, NoExpr: true, Secret: true,
					Description: "Type the same value in the webhook's secret field at the git host. Requests that do not prove it are refused."},
				{Name: "events", Label: "Start on", Type: nodes.TOptions, Default: "push", NoExpr: true, Options: []nodes.Option{
					{Value: "push", Label: "A push to a branch"}, {Value: "tag", Label: "A new tag"},
					{Value: "pull_request", Label: "A pull request opened or updated"}, {Value: "push,tag", Label: "A push or a tag"},
					{Value: "all", Label: "Any of them"}}},
				{Name: "branches", Label: "Only these branches", Type: nodes.TString, NoExpr: true, Placeholder: "main, release/*",
					Description: "Empty: every branch. For a pull request it is the branch it wants to enter."},
			},
			AgentHints: `Production URL: /webhook/<path> (published + active); test URL: /webhook-test/<path>. The secret is required. ` +
				`Output item: {"provider","event": push|tag|pull_request,"repository":"owner/name","url","cloneUrl","ref","branch","tag","commit","before","message","author","sender","number","title","action","baseBranch","payload": the host's own body}. ` +
				`Usual CI: trigger.git -> git.fetch (the code into a volume) -> infra.apply (the YAML files the repository brings, when it has them: what its programs are) -> image.build or job.run (tests) -> infra.action (restart the container that runs the tag).`,
			Sample: map[string]any{"provider": "github", "event": "push", "repository": "harbor-coffee/shop", "url": "https://git.example.com/harbor-coffee/shop",
				"cloneUrl": "https://git.example.com/harbor-coffee/shop.git", "ref": "refs/heads/main", "branch": "main", "tag": "", "commit": "4f2a9c1",
				"before": "9b1e07d", "message": "New prices", "author": "Ana Lima", "sender": "ana"},
		}, passTrigger),
		define(nodes.Descriptor{
			Type: "trigger.called", DisplayName: "When called by another workflow", Category: "trigger", Icon: "corner-down-right", Kind: nodes.KindTrigger,
			Description: "Makes this workflow a reusable step: other workflows run it with the Call workflow block.",
			AgentHints: `Start node of a reusable workflow (like a function). It outputs the items the caller sent. ` +
				`The items produced by the last steps (steps with no outgoing connection) are returned to the caller. ` +
				`The caller runs the published version; draft test runs may call an unpublished one.`,
			Sample: map[string]any{"name": "Ana Lima", "email": "ana@example.com"},
		}, passTrigger),
	}
}
