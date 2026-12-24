package modules

import (
	"context"
	"errors"
	"fmt"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/script"
)

// pollWait is how long one check may wait for news at the service, in
// seconds (long polling).
const pollWait = 20

// poller is a trigger that asks its service for news (TriggerSpec.Poll). It
// implements nodes.PollTrigger.
type poller struct {
	trigger
	req *node // makes its requests, held to the module's hosts
}

func (p *poller) Descriptor() nodes.Descriptor {
	d := p.trigger.Descriptor()
	d.Webhook = ""
	return d
}

// Poll makes one check. state is what the last one left, nil at the first.
func (p *poller) Poll(ctx context.Context, params, cred, state map[string]any) ([]nodes.News, error) {
	return p.ask(ctx, map[string]any{"params": orEmpty(params), "credential": orEmpty(cred), "state": state, "wait": pollWait, "test": false}, cred)
}

func (p *poller) ask(ctx context.Context, input, cred map[string]any) ([]nodes.News, error) {
	ctx = reaching(ctx, p.m.credential(p.spec.Credential), cred)
	v, err := script.RunModule(ctx, p.code, input,
		func(req map[string]any) (map[string]any, error) { return p.req.do(ctx, req) }, nil, time.Minute)
	if err != nil {
		return nil, err
	}
	list, ok := v.([]any)
	if !ok && v != nil {
		return nil, errors.New("poll: execute must return a list of {event, state}")
	}
	if len(list) > maxEvents {
		return nil, fmt.Errorf("poll: more than %d events in one check", maxEvents)
	}
	out := make([]nodes.News, 0, len(list))
	for i, e := range list {
		m, ok := e.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("poll: entry %d is not an object", i)
		}
		ev, _ := m["event"].(map[string]any)
		st, _ := m["state"].(map[string]any)
		out = append(out, nodes.News{Event: domain.Item(ev), State: st})
	}
	return out, nil
}

// Execute passes the event on. A test of the draft has none: it looks for
// news that is waiting and leaves it there.
func (p *poller) Execute(c nodes.Context) (nodes.Result, error) {
	if in := c.Input(); len(in) > 0 && len(in[0]) > 0 {
		return nodes.Main(in), nil
	}
	_, cred, err := c.Credential()
	if err != nil {
		return nil, err
	}
	if cred == nil && p.spec.Credential != "" {
		return nil, fmt.Errorf("choose a %s connection for this step", p.m.credential(p.spec.Credential).DisplayName)
	}
	params := map[string]any{}
	for _, s := range p.spec.Params {
		if params[s.Name], err = c.Param(s.Name, 0); err != nil {
			return nil, fmt.Errorf("%s: %w", s.Name, err)
		}
	}
	news, err := p.ask(c.Ctx(), map[string]any{"params": params, "credential": orEmpty(cred), "state": nil, "wait": 0, "test": true}, cred)
	if err != nil {
		return nil, err
	}
	for i := len(news) - 1; i >= 0; i-- {
		if news[i].Event != nil {
			c.Log("test run: the newest one waiting (it stays waiting for the active workflow)")
			return nodes.Main([]domain.Item{news[i].Event}), nil
		}
	}
	return nil, errors.New("nothing new is waiting at the service: make something happen there and test again (an active workflow takes the news as they arrive)")
}
