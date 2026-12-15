package app

import (
	"context"
	"fmt"
	"os"
	"slices"

	"llmflow/internal/build"
	"llmflow/internal/container"
	"llmflow/internal/domain"
	"llmflow/internal/infra"
	"llmflow/internal/oci"
	"llmflow/internal/runconfig"
	"llmflow/internal/store"
)

// imageBuilder builds image definitions on the built-in engine.
type imageBuilder struct {
	engine *container.Native
	store  *store.Store
	// config gives base images the workspace's registry logins.
	config *runconfig.Resolver
}

func (b imageBuilder) BuildImage(ctx context.Context, def domain.ImageBuild, noCache bool, log func(string)) (infra.BuildOutcome, error) {
	var plan build.Plan
	var err error
	if def.Recipe != "" {
		plan, _, err = build.ParseRecipe([]byte(def.Recipe))
	} else {
		plan, err = build.ParseDockerfile([]byte(def.Dockerfile))
	}
	if err != nil {
		return infra.BuildOutcome{}, err
	}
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
	logins := b.config.BuildLogins(ctx, def.WorkspaceID)
	res, err := b.engine.Build(ctx, container.BuildRequest{Plan: plan, Context: dir, Tag: def.Tag(), Args: def.Args, NoCache: noCache,
		Scope: def.WorkspaceID, Auth: logins.Auth, Log: log})
	if err != nil {
		return infra.BuildOutcome{Steps: res.Steps, Cached: res.Cached}, logins.Explain(err)
	}
	return infra.BuildOutcome{ImageID: res.Image.ID, Steps: res.Steps, Cached: res.Cached}, nil
}

// builderFor returns an image builder when the engine can build (the
// built-in one; Docker builds are not driven by llmflow).
func builderFor(engine container.Engine, st *store.Store, cfg *runconfig.Resolver) infra.ImageBuilder {
	if n, ok := engine.(*container.Native); ok && n != nil {
		return imageBuilder{engine: n, store: st, config: cfg}
	}
	return nil
}
