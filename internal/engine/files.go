package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// FileApplier applies YAML files for a step (the server does it through its
// own REST API, see internal/app).
type FileApplier interface {
	Apply(ctx context.Context, as Acting, files []nodes.File, opt nodes.FilesOpts) ([]nodes.Applied, error)
}

// Acting is a step that changes things as a person could by hand, and that
// person: the one who answers for its run.
type Acting struct {
	WorkspaceID string
	WorkflowID  string
	ExecutionID string
	Step        string // its name
	// Callers are the workflows that called this one, running too.
	Callers []string
	UserID  string
	// Publisher: the person published the version that runs. Otherwise they
	// are testing the draft.
	Publisher bool
	// Assistant: the assistant started the run.
	Assistant bool
}

// SetFiles gives steps what applies YAML files.
func (e *Engine) SetFiles(f FileApplier) { e.opts.Files = f }

func (c *nodeContext) Files() (nodes.Files, error) {
	if c.eng.opts.Files == nil {
		return nil, errors.New("files cannot be applied on this server")
	}
	return stepFiles{c}, nil
}

// stepFiles applies files for one step.
type stepFiles struct{ c *nodeContext }

func (f stepFiles) Apply(ctx context.Context, files []nodes.File, opt nodes.FilesOpts) ([]nodes.Applied, error) {
	as, err := f.c.eng.acting(f.c.ctx, f.c.ex)
	if err != nil {
		return nil, err
	}
	as.Step = f.c.node.Name
	return f.c.eng.opts.Files.Apply(ctx, as, files, opt)
}

// acting finds who answers for a run. For a published version it is who
// published it, whatever started the run: that person chose what it does.
// For a draft it is who is testing it. A draft nobody is testing (the test
// address of a webhook, an error workflow not published yet) has nobody.
func (e *Engine) acting(ctx context.Context, ex *domain.Execution) (Acting, error) {
	from := originOf(ctx, ex)
	as := Acting{WorkspaceID: ex.WorkspaceID, WorkflowID: ex.WorkflowID, ExecutionID: ex.ID,
		Callers: from.callers, UserID: from.tester, Assistant: from.assistant}
	if ex.VersionID != nil {
		v, err := e.store.Version(ctx, *ex.VersionID)
		if err != nil {
			return as, fmt.Errorf("finding who published this workflow: %w", err)
		}
		as.UserID, as.Publisher = v.CreatedBy, true
	}
	if as.UserID == "" {
		return as, errors.New("nobody answers for what this run would change: publish the workflow, or press Run to test it yourself")
	}
	return as, nil
}

// origin is where a run comes from; the workflows it calls share it.
type origin struct {
	tester    string   // the person testing a draft; "" when nobody is
	assistant bool     // the assistant started it
	callers   []string // the workflows that called this one
}

type originKey struct{}

func originOf(ctx context.Context, ex *domain.Execution) origin {
	if o, ok := ctx.Value(originKey{}).(origin); ok {
		return o
	}
	o := origin{assistant: ex.Mode == domain.ModeAgent}
	if ex.VersionID == nil && (o.assistant || ex.Mode == domain.ModeManual) {
		o.tester = ex.CreatedBy
	}
	return o
}

// calledBy is the context of a workflow that parent calls.
func calledBy(ctx context.Context, parent *domain.Execution) context.Context {
	o := originOf(ctx, parent)
	o.callers = append(slices.Clone(o.callers), parent.WorkflowID)
	return context.WithValue(ctx, originKey{}, o)
}
