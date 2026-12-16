package ctl

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"time"
)

// browserLogin signs a terminal in through the panel, like gh auth login:
// it asks the server for a code, opens the panel's page in the browser, and
// waits until a person signed in there authorizes it. Only this terminal,
// which holds the request's secret, can collect the new API key.
func browserLogin(ctx context.Context, s Settings) (token, workspace, user string, err error) {
	c, err := NewClient(s)
	if err != nil {
		return "", "", "", err
	}
	host, _ := os.Hostname()
	var start struct {
		Code      string `json:"code"`
		Secret    string `json:"secret"`
		Path      string `json:"path"`
		ExpiresIn int    `json:"expiresIn"`
		Interval  int    `json:"interval"`
	}
	if err := c.Do(ctx, "POST", "/cli-auth", map[string]any{"name": host}, &start); err != nil {
		return "", "", "", fmt.Errorf("the server did not start a sign-in (is it capivaraflow, at this address?): %w", err)
	}
	link := c.Server + start.Path
	fmt.Fprintf(os.Stderr, "Confirm the code %s in the browser to sign in:\n\n  %s\n\n", start.Code, link)
	if openBrowser(link) {
		fmt.Fprintln(os.Stderr, "The browser was opened. If it did not, open the address above on any device.")
	} else {
		fmt.Fprintln(os.Stderr, "Open the address above in a browser, on this or any other device.")
	}
	fmt.Fprintln(os.Stderr, "Waiting for the answer… (Ctrl+C cancels)")
	every := time.Duration(start.Interval) * time.Second
	if every <= 0 {
		every = 2 * time.Second
	}
	deadline := time.Now().Add(time.Duration(start.ExpiresIn) * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return "", "", "", ctx.Err()
		case <-time.After(every):
		}
		var res struct {
			Status    string `json:"status"`
			Token     string `json:"token"`
			Workspace string `json:"workspace"`
			User      string `json:"user"`
		}
		if err := c.Do(ctx, "POST", "/cli-auth/poll", map[string]any{"code": start.Code, "secret": start.Secret}, &res); err != nil {
			var apiErr *APIError
			if errors.As(err, &apiErr) && apiErr.Status >= 500 {
				continue // the server restarting: keep waiting
			}
			return "", "", "", err
		}
		switch res.Status {
		case "approved":
			return res.Token, res.Workspace, res.User, nil
		case "denied":
			return "", "", "", errors.New("the sign-in was refused in the browser")
		}
	}
	return "", "", "", errors.New("nobody answered in 10 minutes; run capi auth login again")
}

// openBrowser tries to open link in the desktop's browser; false when there
// is no desktop (an SSH session, a server).
func openBrowser(link string) bool {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", link)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", link)
	default:
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			return false
		}
		cmd = exec.Command("xdg-open", link)
	}
	cmd.Stdout, cmd.Stderr = nil, nil
	return cmd.Start() == nil
}
