package app

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sort"
	"time"

	"go.yaml.in/yaml/v3"

	"capivaraflow/internal/auth"
	"capivaraflow/internal/ctl"
	"capivaraflow/internal/domain"
)

// CtlFileName is the file in data_dir that lets capi ctl on this machine
// work without logging in, like k3s.yaml: the server's address and an API
// key of its first administrator, readable by the server's user only.
const CtlFileName = "ctl.yaml"

// keepCtlFile writes data_dir/ctl.yaml once there is an administrator, and
// keeps its address current. A key revoked in Settings is replaced at the
// next start; set ctl_file: false to stop writing it.
func (a *App) keepCtlFile(ctx context.Context, https bool) {
	if !a.Cfg.CtlFile {
		return
	}
	for {
		done, err := a.writeCtlFile(ctx, https)
		if err != nil {
			a.Log.Warn("ctl.yaml", "error", err)
		}
		if done || err != nil {
			return
		}
		// No administrator yet (setup not done): look again soon.
		select {
		case <-ctx.Done():
			return
		case <-time.After(15 * time.Second):
		}
	}
}

func (a *App) writeCtlFile(ctx context.Context, https bool) (bool, error) {
	file := filepath.Join(a.Cfg.DataDir, CtlFileName)
	host := a.Cfg.Address
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	scheme := "http://"
	if https {
		scheme = "https://"
	}
	server := scheme + net.JoinHostPort(host, a.Cfg.Port)

	var cur ctl.Settings
	if data, err := os.ReadFile(file); err == nil && yaml.Unmarshal(data, &cur) == nil && cur.Token != "" {
		if _, _, err := a.Store.APIKeyUser(ctx, auth.HashToken(cur.Token)); err == nil {
			if cur.Server == server {
				return true, nil
			}
			cur.Server = server
			return true, saveCtlFile(file, cur)
		}
	}
	users, err := a.Store.ListUsers(ctx)
	if err != nil {
		return false, err
	}
	sort.Slice(users, func(i, j int) bool { return users[i].CreatedAt.Before(users[j].CreatedAt) })
	var admin domain.User
	for _, u := range users {
		if u.IsAdmin {
			admin = u
			break
		}
	}
	if admin.ID == "" {
		return false, nil
	}
	wss, err := a.Store.UserWorkspaces(ctx, admin.ID)
	if err != nil {
		return false, err
	}
	if len(wss) == 0 {
		return false, errors.New("the first administrator belongs to no workspace")
	}
	token, hash, err := auth.NewToken("lf_")
	if err != nil {
		return false, err
	}
	k, err := a.Store.CreateAPIKey(ctx, admin.ID, "This server's ctl.yaml", token[:10], hash, []string{"api"}, false)
	if err != nil {
		return false, err
	}
	_ = a.Store.Audit(ctx, domain.AuditEvent{WorkspaceID: wss[0].ID, UserID: admin.ID, Actor: domain.ActorSystem, Action: "apikey.create",
		Target: k.ID, TargetName: k.Name, Details: map[string]any{"file": file}})
	s := ctl.Settings{Server: server, Token: token, Workspace: wss[0].ID, Insecure: https}
	if err := saveCtlFile(file, s); err != nil {
		return false, err
	}
	a.Log.Info("capi ctl on this machine uses " + file + " (copy it to ~/.config/capivaraflow/ctl.yaml elsewhere)")
	return true, nil
}

func saveCtlFile(file string, s ctl.Settings) error {
	data, err := yaml.Marshal(s)
	if err != nil {
		return err
	}
	head := []byte("# capi ctl login for this server, written by capivaraflow (ctl_file).\n" +
		"# Anyone who reads it acts as an administrator: keep it private.\n" +
		"# On another machine: copy it to ~/.config/capivaraflow/ctl.yaml and change server.\n")
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, append(head, data...), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}
