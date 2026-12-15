package app

import (
	"context"
	"fmt"
	"os"
	"slices"

	"capivaraflow/internal/build"
	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra"
	"capivaraflow/internal/oci"
	"capivaraflow/internal/runconfig"
	"capivaraflow/internal/store"
)

// imageBuilder builds image definitions on the built-in engine.
type imageBuilder struct {
	engine *container.Native
	store  *store.Store
	// config gives base images the workspace's registry logins.
	config *runconfig.Resolver
}

func (b imageBuilder) BuildImage(ctx context.Context, def domain.ImageBuild, noCache bool, log func(string)) (infra.BuildOutcome, error) {
	dir := ""
	if c := def.Context; c != nil {
		owned, err := b.store.Volumes(ctx, def.WorkspaceID)
		if err != nil {
			return infra.BuildOutcome{}, err
		}
		if !slices.Contains(owned, c.Volume) {
			return infra.BuildOutcome{}, fmt.Errorf("volume %s is not one of this workspace's volumes", c.Volume)
		}
		vol, err := b.engine.VolumeDir(c.Volume)
		if err != nil {
			return infra.BuildOutcome{}, fmt.Errorf("volume %s does not exist yet", c.Volume)
		}
		if dir, err = oci.SecureJoin(vol, c.Path); err != nil {
			return infra.BuildOutcome{}, err
		}
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			return infra.BuildOutcome{}, fmt.Errorf("%s is not a folder of volume %s", c.Path, c.Volume)
		}
	}
	var plan build.Plan
	var err error
	switch {
	case def.FromContext():
		file, jerr := oci.SecureJoin(dir, def.Context.Dockerfile)
		if jerr != nil {
			return infra.BuildOutcome{}, jerr
		}
		fi, serr := os.Stat(file)
		if serr != nil || !fi.Mode().IsRegular() {
			return infra.BuildOutcome{}, fmt.Errorf("%s is not among the files of volume %s yet", def.Context.Dockerfile, def.Context.Volume)
		}
		if fi.Size() > 1<<20 {
			return infra.BuildOutcome{}, fmt.Errorf("%s is too large to be a Dockerfile", def.Context.Dockerfile)
		}
		raw, rerr := os.ReadFile(file)
		if rerr != nil {
			return infra.BuildOutcome{}, rerr
		}
		plan, err = build.ParseDockerfile(raw)
	case def.Recipe != "":
		plan, _, err = build.ParseRecipe([]byte(def.Recipe))
	default:
		plan, err = build.ParseDockerfile([]byte(def.Dockerfile))
	}
	if err != nil {
		return infra.BuildOutcome{}, err
	}
	logins := b.config.BuildLogins(ctx, def.WorkspaceID)
	res, err := b.engine.Build(ctx, container.BuildRequest{Plan: plan, Context: dir, Tag: def.Tag(), Args: def.Args, NoCache: noCache,
		Scope: def.WorkspaceID, Auth: logins.Auth, Log: log})
	if err != nil {
		return infra.BuildOutcome{Steps: res.Steps, Cached: res.Cached}, logins.Explain(err)
	}
	return infra.BuildOutcome{ImageID: res.Image.ID, Steps: res.Steps, Cached: res.Cached}, nil
}

// builderFor returns an image builder when the engine can build (the
// built-in one; Docker builds are not driven by capivaraflow).
func builderFor(engine container.Engine, st *store.Store, cfg *runconfig.Resolver) infra.ImageBuilder {
	if n, ok := engine.(*container.Native); ok && n != nil {
		return imageBuilder{engine: n, store: st, config: cfg}
	}
	return nil
}
