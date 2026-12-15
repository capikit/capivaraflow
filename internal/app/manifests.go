package app

import (
	"context"
	"errors"
	"strings"

	"capivaraflow/internal/api"
	"capivaraflow/internal/ctl"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
)

// applyManifest applies one document of the manifests folder in a
// workspace through the server's own API, as the workspace's owner, the
// way capi ctl apply --publish does.
func applyManifest(ctx context.Context, st *store.Store, srv *api.Server, ws domain.Workspace, data []byte) (string, error) {
	members, err := st.ListMembers(ctx, ws.ID)
	if err != nil {
		return "", err
	}
	var owner domain.User
	for _, m := range members {
		if m.Role == domain.RoleOwner {
			if owner, err = st.UserByID(ctx, m.UserID); err != nil {
				return "", err
			}
			break
		}
	}
	if owner.ID == "" {
		return "", errors.New("the workspace has no owner to act as")
	}
	c := ctl.NewInProcess(ws.ID, srv.InProcess(owner, "manifests"))
	res, err := ctl.Apply(ctx, c, data, true, false)
	if err != nil {
		return "", err
	}
	msg := res.Message
	for _, n := range res.Notes {
		if strings.HasPrefix(n, "warning: ") {
			msg += " (" + n + ")"
		}
	}
	return msg, nil
}
