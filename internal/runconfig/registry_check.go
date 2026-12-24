package runconfig

import (
	"context"

	"capivaraflow/internal/domain"
)

// CheckRegistry verifies an explicit registry connection: it exists, is a
// container registry login and is for the image's registry (a login is
// never sent to another registry). Empty needs no check: the pull picks
// the connection for the image's registry by itself.
func CheckRegistry(ctx context.Context, c *Resolver, ws, image, name string) error {
	if name == "" {
		return nil
	}
	if c == nil {
		return domain.Invalid("registry", "connections are unavailable on this server")
	}
	return c.CheckRegistry(ctx, ws, image, name)
}
