package events

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/runconfig"
)

// EnsureImage makes sure image is on the server like eng.EnsureImage,
// pulling it with login (see runconfig.RegistryLogin), and records Pulling
// and Pulled when it had to be downloaded, or Failed when that did not
// work; a pull the registry refused says which connection to add or fix.
// An image already present records nothing.
func (r *Recorder) EnsureImage(ctx context.Context, eng container.Engine, obj Object, image string, login runconfig.Login) error {
	var once sync.Once
	pulling := false
	var start time.Time
	progress := func(string, ...any) { // only called while downloading
		once.Do(func() {
			pulling, start = true, time.Now()
			if login.Connection != "" {
				r.Normal(obj, domain.ReasonPulling, "Pulling image %s (login: %s)", image, login.Connection)
			} else {
				r.Normal(obj, domain.ReasonPulling, "Pulling image %s", image)
			}
		})
	}
	err := runconfig.ExplainPull(eng.EnsureImage(ctx, image, login.Auth, false, progress), login)
	switch {
	case err != nil:
		r.Warning(obj, domain.ReasonFailed, "Failed to pull image %s: %v", image, err)
	case pulling:
		r.Normal(obj, domain.ReasonPulled, "Pulled image %s in %s", image, time.Since(start).Round(100*time.Millisecond))
	}
	if err != nil {
		return Reported{fmt.Errorf("image %s: %w", image, err)}
	}
	return nil
}

// Reported wraps an error already recorded as an event, so a caller that
// records the errors it gets does not record it twice.
type Reported struct{ error }

func (e Reported) Unwrap() error { return e.error }

// IsReported tells whether err was already recorded as an event.
func IsReported(err error) bool {
	var r Reported
	return errors.As(err, &r)
}
