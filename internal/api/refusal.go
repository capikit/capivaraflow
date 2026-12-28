package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/scheduler"
)

// refusal is a "no" that screens say in the person's language: code names the
// text (refusal.<code> in dict.ts) and values fill it in. The others read the
// message.
type refusal struct {
	status  int
	code    string
	message string
	values  map[string]any
}

func (e *refusal) Error() string { return e.message }

func (e *refusal) Unwrap() error {
	if e.status == http.StatusConflict {
		return domain.ErrConflict
	}
	return domain.ErrInvalid
}

func (e *refusal) write(w http.ResponseWriter) {
	writeJSON(w, e.status, map[string]any{"error": map[string]any{"code": e.code, "message": e.message, "values": e.values}})
}

// complete refuses to publish steps that cannot do their work: a setting they
// need is empty, or their connection is not there. What was published before
// goes on as it is.
func (s *Server) complete(ctx context.Context, ws string, g domain.Graph) error {
	for _, n := range g.Nodes {
		node, ok := s.Engine.Registry().Get(n.Type)
		if !ok || n.Disabled {
			continue
		}
		d := node.Descriptor()
		if missing := nodes.Missing(d, n.Params); len(missing) > 0 {
			return &refusal{http.StatusBadRequest, "publish_setting", fmt.Sprintf("step %q: fill in %q (%s) before publishing", n.Name, missing[0].Label, missing[0].Name),
				map[string]any{"step": n.Name, "setting": missing[0].Label}}
		}
		lacks := d.LacksConnection(n)
		if len(d.Credentials) > 0 && n.Credential != "" && !strings.HasPrefix(n.Credential, domain.ContainerConnection) {
			_, err := s.Store.Credential(ctx, ws, n.Credential)
			if lacks = err != nil; lacks && !errors.Is(err, domain.ErrNotFound) {
				return err
			}
		}
		if lacks {
			return &refusal{http.StatusBadRequest, "publish_connection", fmt.Sprintf("step %q: choose its connection before publishing", n.Name),
				map[string]any{"step": n.Name}}
		}
	}
	return nil
}

// addressesFree refuses to switch on a workflow with a form or a webhook at an
// address another one answers at. The other is named only to who may see it.
func (s *Server) addressesFree(ctx context.Context, userID string, wf domain.Workflow, g domain.Graph) error {
	mine := map[scheduler.Address]string{}
	for _, n := range g.Nodes {
		a, ok := scheduler.AddressOf(n)
		if !ok {
			continue
		}
		if other, taken := mine[a]; taken {
			return &refusal{http.StatusConflict, "address_twice", fmt.Sprintf("the steps %q and %q have the same address (%s): change one of them", other, n.Name, a.Path),
				map[string]any{"step": n.Name, "other": other, "path": a.Path}}
		}
		mine[a] = n.Name
	}
	if len(mine) == 0 {
		return nil
	}
	active, err := s.Store.ActiveWorkflows(ctx)
	if err != nil {
		return err
	}
	for _, aw := range active {
		if aw.Workflow.ID == wf.ID {
			continue
		}
		for _, n := range aw.Version.Graph.Nodes {
			a, ok := scheduler.AddressOf(n)
			step, taken := mine[a]
			if !ok || !taken {
				continue
			}
			out := &refusal{http.StatusConflict, "address_taken", fmt.Sprintf("step %q: another workflow already uses the address %q; choose another path", step, a.Path),
				map[string]any{"step": step, "path": a.Path}}
			if _, err := s.Store.MemberRole(ctx, aw.Workflow.WorkspaceID, userID); err == nil {
				out.code, out.values["workflow"] = "address_taken_by", aw.Workflow.Name
				out.message = fmt.Sprintf("step %q: the workflow %q already uses the address %q; choose another path", step, aw.Workflow.Name, a.Path)
			}
			return out
		}
	}
	return nil
}
