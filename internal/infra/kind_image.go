package infra

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/runconfig"
)

// Images live in the server's image store, which every workspace shares:
// a workspace sees the images it may use (public ones, and those it pulled
// with its own login or built). Removing one is for instance
// administrators (Opts.Admin).

type imageKind struct{ m *Manager }
type buildKind struct{ m *Manager }

func (k imageKind) visible(ctx context.Context, ws string) ([]container.ImageInfo, error) {
	if k.m.Engine == nil {
		return nil, nil
	}
	list, err := k.m.Engine.Images(ctx)
	if err != nil {
		return nil, err
	}
	return container.VisibleImages(k.m.Engine, list, ws), nil
}

func imageObject(name string, im container.ImageInfo) resource.Object {
	state := resource.StateIdle
	if im.InUse {
		state = resource.StateReady
	}
	id := strings.TrimPrefix(im.ID, "sha256:")
	if len(id) > 12 {
		id = id[:12]
	}
	return resource.Object{Kind: "image", Name: name, Spec: map[string]any{},
		Status: &resource.Status{State: state, Summary: fmt.Sprintf("%.1f MB", im.SizeMB), Details: im},
		Meta:   &resource.Meta{CreatedAt: im.Created, UpdatedAt: im.Created}}
}

func (k imageKind) List(ctx context.Context, ws string) ([]resource.Object, error) {
	list, err := k.visible(ctx, ws)
	if err != nil {
		return nil, err
	}
	var out []resource.Object
	for _, im := range list {
		if len(im.Tags) == 0 {
			id := strings.TrimPrefix(im.ID, "sha256:")
			if len(id) > 12 {
				id = id[:12]
			}
			out = append(out, imageObject(id, im))
		}
		for _, t := range im.Tags {
			out = append(out, imageObject(t, im))
		}
	}
	return out, nil
}

func (k imageKind) Get(ctx context.Context, ws, name string) (resource.Object, error) {
	list, err := k.visible(ctx, ws)
	if err != nil {
		return resource.Object{}, err
	}
	short := strings.TrimPrefix(name, "docker.io/library/")
	for _, im := range list {
		for _, t := range im.Tags {
			if t == name || t == short || t == short+":latest" {
				return imageObject(t, im), nil
			}
		}
		if id := strings.TrimPrefix(im.ID, "sha256:"); len(name) >= 6 && strings.HasPrefix(id, strings.TrimPrefix(name, "sha256:")) {
			return imageObject(name, im), nil
		}
	}
	return resource.Object{}, fmt.Errorf("%w: image %q", domain.ErrNotFound, name)
}

// save pulls the image.
func (k imageKind) Save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt Opts) error {
	var spec resource.ImageSpec
	if err := resource.DecodeSpec(obj, &spec); err != nil {
		return err
	}
	if k.m.Engine == nil {
		return ErrUnavailable
	}
	if err := k.m.checkRegistry(ctx, ws, obj.Name, spec.Registry); err != nil {
		return err
	}
	if opt.DryRun {
		return nil
	}
	login, err := k.m.Config.RegistryLogin(ctx, ws, obj.Name, spec.Registry)
	if err != nil {
		return err
	}
	if err := k.m.Engine.EnsureImage(ctx, obj.Name, login.Auth, true, nil); err != nil {
		return domain.Invalid("name", runconfig.ExplainPull(err, login).Error())
	}
	return nil
}

func (k imageKind) Remove(ctx context.Context, ws string, obj resource.Object, opt Opts) error {
	if !opt.Admin {
		return fmt.Errorf("%w: only instance administrators remove images: every workspace shares them", domain.ErrForbidden)
	}
	if err := k.m.Engine.RemoveImage(ctx, obj.Name); err != nil {
		return domain.Invalid("name", err.Error())
	}
	return nil
}

func (k imageKind) Act(ctx context.Context, ws string, obj *resource.Object, action string, args map[string]any, opt Opts) (any, error) {
	switch action {
	case "tag":
		as := strings.TrimSpace(desk.ArgString(args, "as"))
		if err := resource.ValidImageName(as); err != nil {
			return nil, domain.Invalid("as", "the new name is an image reference, like myapp:stable")
		}
		t, ok := k.m.Engine.(interface {
			TagImage(src, dst, scope string) error
		})
		if !ok {
			return nil, domain.Invalid("action", "this server's engine cannot tag images")
		}
		if opt.DryRun {
			return map[string]any{"message": fmt.Sprintf("image %s would also be named %s", obj.Name, as)}, nil
		}
		if err := t.TagImage(obj.Name, as, ws); err != nil {
			return nil, domain.Invalid("as", err.Error())
		}
		return map[string]any{"message": fmt.Sprintf("image %s is also named %s", obj.Name, as)}, nil
	case "prune":
		if !opt.Admin {
			return nil, fmt.Errorf("%w: only instance administrators remove images: every workspace shares them", domain.ErrForbidden)
		}
		if opt.DryRun {
			return map[string]any{"message": "unused images would be removed"}, nil
		}
		return k.m.PruneImages(ctx, desk.ArgBool(args, "all"))
	}
	return nil, domain.Invalid("action", "unknown action "+action)
}

// Builds.

func (m *Manager) buildObject(ctx context.Context, b domain.ImageBuild) resource.Object {
	spec := resource.BuildSpec{Dockerfile: b.Dockerfile, Recipe: b.Recipe, Args: b.Args}
	if c := b.Context; c != nil {
		spec.Context = &resource.BuildContext{Volume: c.Volume, Path: c.Path, Dockerfile: c.Dockerfile}
	}
	st := &resource.Status{Summary: b.Status, Details: map[string]any{"image": b.Tag(), "builtAt": b.BuiltAt, "steps": b.Steps, "cached": b.Cached}}
	switch b.Status {
	case "ready":
		st.State = resource.StateReady
		st.Summary = "built " + b.Tag()
	case "building":
		st.State = resource.StateProgressing
	case "failed":
		st.State, st.Reason, st.Message = resource.StateFailed, "BuildFailed", b.Error
	default:
		st.State, st.Summary = resource.StateIdle, "not built yet"
	}
	return resource.Object{Kind: "build", Name: b.Name, Project: m.ProjectName(ctx, b.WorkspaceID, b.ProjectID),
		Spec: resource.EncodeSpec(spec), Status: st, Meta: &resource.Meta{CreatedAt: b.CreatedAt, UpdatedAt: b.UpdatedAt, CreatedBy: b.CreatedBy}}
}

func (k buildKind) List(ctx context.Context, ws string) ([]resource.Object, error) {
	list, err := k.m.Images(ctx, ws)
	if err != nil {
		return nil, err
	}
	out := make([]resource.Object, 0, len(list))
	for _, b := range list {
		out = append(out, k.m.buildObject(ctx, b))
	}
	return out, nil
}

func (k buildKind) Get(ctx context.Context, ws, name string) (resource.Object, error) {
	b, err := k.m.Image(ctx, ws, name)
	if err != nil || b.Name != name {
		return resource.Object{}, fmt.Errorf("%w: build %q", domain.ErrNotFound, name)
	}
	return k.m.buildObject(ctx, b), nil
}

func (k buildKind) Save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt Opts) error {
	var spec resource.BuildSpec
	if err := resource.DecodeSpec(obj, &spec); err != nil {
		return err
	}
	b := domain.ImageBuild{WorkspaceID: ws, Name: obj.Name, Dockerfile: spec.Dockerfile, Recipe: spec.Recipe, Args: spec.Args, CreatedBy: opt.UserID}
	if c := spec.Context; c != nil {
		if _, err := k.m.Store.InfraResource(ctx, ws, "volume", c.Volume); errors.Is(err, domain.ErrNotFound) && !desk.IsPlanned(ctx, "volume", c.Volume) {
			return domain.Invalid("context", fmt.Sprintf("there is no volume %q", c.Volume))
		}
		b.Context = &domain.BuildContext{Volume: c.Volume, Path: c.Path, Dockerfile: c.Dockerfile}
	}
	var err error
	if b.ProjectID, err = k.m.ProjectRef(ctx, ws, obj.Project); err != nil {
		return err
	}
	if opt.DryRun {
		return b.Normalize()
	}
	_, err = k.m.SaveImage(ctx, b)
	return err
}

func (k buildKind) Remove(ctx context.Context, ws string, obj resource.Object, opt Opts) error {
	return k.m.DeleteImage(ctx, ws, obj.Name)
}

func (k buildKind) Act(ctx context.Context, ws string, obj *resource.Object, action string, args map[string]any, opt Opts) (any, error) {
	switch action {
	case "run":
		if opt.DryRun {
			return map[string]any{"message": "build " + obj.Name + " would start"}, nil
		}
		b, err := k.m.StartBuild(ctx, ws, obj.Name, desk.ArgBool(args, "noCache"))
		if err != nil {
			return nil, domain.Invalid("name", err.Error())
		}
		return k.m.buildObject(ctx, b), nil
	case "stop":
		if opt.DryRun {
			return map[string]any{"message": "build " + obj.Name + " would stop"}, nil
		}
		if err := k.m.StopBuild(ctx, ws, obj.Name); err != nil {
			return nil, domain.Invalid("name", err.Error())
		}
		return map[string]any{"message": "stopping"}, nil
	case "logs":
		b, err := k.m.Image(ctx, ws, obj.Name)
		if err != nil {
			return nil, err
		}
		return map[string]any{"status": b.Status, "output": b.Log}, nil
	}
	return nil, domain.Invalid("action", "unknown action "+action)
}
