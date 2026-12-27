package ctl

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
)

// runScenario makes a project, has the assistant build in it what the scenario
// asks for, uses what was built and judges it. The project goes away with all
// that is in it unless keep is set.
func (c *Client) runScenario(cmd *cobra.Command, s scenario, provider, model string, keep bool) (res scenarioResult) {
	ctx, start := cmd.Context(), time.Now()
	res = scenarioResult{Name: s.Name}
	defer func() {
		res.Passed = len(res.Problems) == 0
		res.Seconds = int(time.Since(start).Seconds())
	}()
	fail := func(err error) scenarioResult {
		res.Problems = append(res.Problems, err.Error())
		return res
	}
	name := fmt.Sprintf("scenario: %s (%s)", s.Name, start.Format("01-02 15:04:05"))
	var p struct {
		ID string `json:"id"`
	}
	if err := c.Do(ctx, "POST", c.ws("/projects"), map[string]any{"name": name}, &p); err != nil {
		return fail(err)
	}
	if keep {
		res.Project = name
	} else {
		defer func() {
			if err := c.dropProject(context.WithoutCancel(ctx), p.ID); err != nil {
				fmt.Fprintf(os.Stderr, "The project %q could not be deleted: %v\n", name, err)
			}
		}()
	}
	if err := c.give(ctx, p.ID, s.Given); err != nil {
		return fail(err)
	}
	// Named as the screens name a new one: giving it a name is the assistant's.
	var wf workflowSummary
	if err := c.Do(ctx, "POST", c.ws("/workflows"), map[string]any{"name": "Untitled workflow", "projectId": p.ID}, &wf); err != nil {
		return fail(err)
	}
	if keep {
		res.Workflow = wf.ID
	}
	conv, err := c.converse(cmd, s, "/workflows/"+wf.ID, provider, model, start.Add(s.Timeout))
	res.told(conv)
	if err != nil {
		return fail(err)
	}
	t := &trial{c: c, ctx: ctx, project: p.ID, flow: wf.ID, given: s.Given, seen: map[string]bool{}}
	if err := t.look(); err != nil {
		return fail(err)
	}
	res.Steps = len(t.workflow().Graph.Nodes)
	t.judge(s.Expect)
	t.use(s.Expect)
	res.Problems = t.problems
	return res
}

// give makes the tables a scenario starts from. They are its own: a table of
// the workspace with the same name is left alone and the scenario does not run.
func (c *Client) give(ctx context.Context, project string, given map[string]string) error {
	for name, text := range given {
		var ae *APIError
		err := c.Do(ctx, "GET", c.ws(tablePath(name)), nil, nil)
		if err == nil {
			return fmt.Errorf("the workspace already has a table %q; a scenario makes its own: rename or delete that one first", name)
		}
		if !errors.As(err, &ae) || ae.Status != 404 {
			return err
		}
		q := url.Values{"create": {"1"}, "tz": {localZone()}}
		resp, err := c.Stream(ctx, "POST", c.ws(tablePath(name)+"/import")+"?"+q.Encode(), strings.NewReader(withDays(text, time.Now())), "text/csv")
		if err != nil {
			return fmt.Errorf("the table %s: %w", name, err)
		}
		resp.Body.Close()
		if err := c.Do(ctx, "PATCH", c.ws(tablePath(name)), map[string]any{"projectId": project}, nil); err != nil {
			return fmt.Errorf("the table %s: %w", name, err)
		}
	}
	return nil
}

// converse sends the scenario's messages, each once the assistant finished
// with the one before.
func (c *Client) converse(cmd *cobra.Command, s scenario, path, provider, model string, deadline time.Time) (conv conversation, err error) {
	ctx := cmd.Context()
	for _, text := range append([]string{s.Ask}, s.Then...) {
		body := map[string]any{"text": text, "mode": s.Mode, "model": model, "timezone": localZone()}
		if provider != "" {
			body["providerId"] = provider
		}
		if err = c.Do(ctx, "POST", c.ws(path+"/conversation/messages"), body, nil); err != nil {
			return conv, err
		}
		if conv, err = c.waitAssistant(ctx, cmd, path, deadline); err != nil {
			_ = c.Do(context.WithoutCancel(ctx), "POST", c.ws(path+"/conversation/stop"), nil, nil)
			return conv, err
		}
	}
	return conv, nil
}

// told reads a finished conversation: the assistant's last words to the
// person, and the tokens the model read and wrote.
func (r *scenarioResult) told(conv conversation) {
	r.Messages = len(conv.Messages)
	for _, m := range conv.Messages {
		r.TokensIn += m.InputTokens
		r.TokensOut += m.OutputTokens
		if text := strings.TrimSpace(messageText(m)); m.Role == "assistant" && text != "" {
			r.Said = text
		}
	}
}

// scenarioPoll is how often a scenario looks at the conversation and at runs.
var scenarioPoll = time.Second

// waitAssistant waits for the assistant to finish its turn. The form for a
// connection is closed, as somebody without those details at hand does: the
// work goes on without it. A question or an approval counts as a failure:
// nobody is there to answer.
func (c *Client) waitAssistant(ctx context.Context, cmd *cobra.Command, path string, deadline time.Time) (conversation, error) {
	for pause := scenarioPoll / 8; ; pause = min(2*pause, scenarioPoll) {
		select {
		case <-ctx.Done():
			return conversation{}, ctx.Err()
		case <-time.After(pause):
		}
		conv, err := c.conversation(cmd, path)
		if err != nil {
			return conv, err
		}
		if len(conv.Pending) > 0 && conv.Pending[0]["kind"] == "credential" {
			if err := c.Do(ctx, "POST", c.ws("/interactions/"+url.PathEscape(fmt.Sprint(conv.Pending[0]["id"]))), map[string]any{"approved": false}, nil); err != nil {
				return conv, err
			}
			pause = scenarioPoll / 8
			continue
		}
		if len(conv.Pending) > 0 {
			return conv, fmt.Errorf("the assistant stopped to ask (%v): %s", conv.Pending[0]["kind"], interactionSummary(conv.Pending[0]))
		}
		if !conv.Busy {
			if conv.LastError != "" {
				return conv, fmt.Errorf("the assistant stopped: %s", conv.LastError)
			}
			return conv, nil
		}
		if time.Now().After(deadline) {
			return conv, errors.New("the assistant was still working when the scenario's time ended")
		}
	}
}

// dropProject deletes a project a scenario made with everything in it. All of
// it is the scenario's: what the assistant makes for a workflow, and what the
// workflow makes, goes in the workflow's project.
func (c *Client) dropProject(ctx context.Context, id string) error {
	var failed error
	drop := func(path string) {
		if err := c.Do(ctx, "DELETE", c.ws(path), nil, nil); err != nil && failed == nil {
			failed = err
		}
	}
	var d struct {
		Workflows []workflowSummary `json:"workflows"`
		Counts    struct {
			Infra int `json:"infra"`
		} `json:"counts"`
	}
	if err := c.Do(ctx, "GET", c.ws("/projects/"+id), nil, &d); err != nil {
		return err
	}
	in := "?project=" + url.QueryEscape(id)
	for _, w := range d.Workflows {
		var runs []execution
		_ = c.Do(ctx, "GET", c.ws("/executions?workflowId="+w.ID), nil, &runs)
		for _, ex := range runs {
			if !finished(ex.Status) { // one that waits for somebody would wait for days
				_ = c.Do(ctx, "POST", c.ws("/executions/"+ex.ID+"/stop"), nil, nil)
			}
		}
		drop("/workflows/" + w.ID + "?resources=delete")
	}
	if d.Counts.Infra > 0 {
		// The catalog names what runs before what it uses, as they must go.
		for _, kind := range resource.KindNames() {
			var list []struct {
				Name string `json:"name"`
			}
			if err := c.Do(ctx, "GET", c.ws("/infra/"+kind+in), nil, &list); err != nil {
				continue // a kind this server has no list of
			}
			for _, r := range list {
				drop("/infra/" + kind + "/" + url.PathEscape(r.Name))
			}
		}
	}
	var apps []domain.App
	_ = c.Do(ctx, "GET", c.ws("/apps"+in), nil, &apps)
	for _, a := range apps {
		drop("/apps/" + a.ID)
	}
	var tables []tableInfo
	_ = c.Do(ctx, "GET", c.ws("/tables"+in), nil, &tables)
	for _, t := range tables {
		drop(tablePath(t.Name))
	}
	if err := c.Do(ctx, "DELETE", c.ws("/projects/"+id), nil, nil); err != nil {
		return errors.Join(failed, err)
	}
	return nil
}
