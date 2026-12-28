package service

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strings"
	"time"

	"capivaraflow/internal/config"
)

// capivaraflow.socket holds the ports the service listens on, so an address
// changed in the settings has to reach that unit too: a restart of the
// service alone would leave it on the old ones.
const socketUnit = "capivaraflow.socket"

// isRoot is replaced in tests.
var isRoot = func() bool { return os.Geteuid() == 0 }

// Restart restarts capivaraflow with the settings as they are now, its
// addresses and ports included. It lets running work finish first, unless
// now. With settings the server does not start with, nothing is touched.
func (l Layout) Restart(ctx context.Context, now bool, wait time.Duration, out io.Writer) error {
	if !systemdRun() {
		return ErrNoSystemd
	}
	was := l.Endpoint(ctx)
	before, moved, err := l.writePorts(ctx, out)
	if err != nil {
		return err
	}
	if moved {
		was = endpoint(before[0], strings.HasPrefix(was, "https"))
	}
	switch {
	case now:
		return restartNow(ctx, was, l.Endpoint(ctx), moved, wait, out)
	case moved:
		return movePorts(ctx, out)
	}
	return Systemctl(ctx, "restart")
}

// Start starts capivaraflow with the settings as they are now, as Restart
// does; one that runs already is left alone.
func (l Layout) Start(ctx context.Context, out io.Writer) error {
	if systemdRun() && show(ctx, "ActiveState") != "active" {
		if _, moved, err := l.writePorts(ctx, out); err != nil {
			return err
		} else if moved {
			return movePorts(ctx, out)
		}
	}
	return Systemctl(ctx, "start")
}

// writePorts writes capivaraflow.socket again when the settings name other
// addresses than the ones it holds, which it returns. Only root can: for
// anyone else systemd asks for the right to restart, and the ports stay.
func (l Layout) writePorts(ctx context.Context, out io.Writer) (was []string, moved bool, err error) {
	if !isRoot() {
		return nil, false, nil
	}
	if err := l.startable(); err != nil {
		return nil, false, err
	}
	addrs, err := l.Listens(ctx)
	if err != nil {
		return nil, false, err
	}
	old, err := os.ReadFile(l.Socket())
	if err != nil {
		return nil, false, nil // installed before capivaraflow had it: install adds it
	}
	file := l.SocketFile(addrs)
	was, now := held(old), held(file)
	if len(was) == 0 || slices.Equal(was, now) {
		return was, false, nil
	}
	if _, err := WriteIfChanged(l.Socket(), file, 0o644); err != nil {
		return was, false, err
	}
	if _, err := systemctlOut(ctx, "daemon-reload"); err != nil {
		return was, false, err
	}
	fmt.Fprintf(out, "==> Moving capivaraflow from %s to %s\n", strings.Join(was, ", "), strings.Join(now, ", "))
	return was, true, nil
}

// startable says what in config.yaml keeps the server from starting.
func (l Layout) startable() error {
	data, err := os.ReadFile(l.Config())
	if err != nil {
		return err
	}
	var wrong []string
	for _, p := range config.Validate(data) {
		if !p.Warning {
			wrong = append(wrong, fmt.Sprintf("%s: %s", l.Config(), p))
		}
	}
	if len(wrong) > 0 {
		return fmt.Errorf("%s\ncapivaraflow does not start with that, so nothing was changed: fix it and run this again", strings.Join(wrong, "\n"))
	}
	return nil
}

// movePorts hands the ports over after capivaraflow.socket changed: the
// service and the unit let go of the old ones, the unit takes the new ones,
// and the service gets them from it.
func movePorts(ctx context.Context, out io.Writer) error {
	// Both at once, or whoever connects in between starts the service again
	// with the old ones.
	if _, err := systemctlOut(ctx, "stop", unit, socketUnit); err != nil {
		return err
	}
	if _, err := systemctlOut(ctx, "start", socketUnit); err != nil {
		fmt.Fprintf(out, "warning: the ports are not kept open across restarts (%s did not start): %v\n", socketUnit, err)
	}
	_, err := systemctlOut(ctx, "start", unit)
	return err
}

// held gives the addresses a socket unit listens on ("host:port" or ":port").
func held(socketFile []byte) []string {
	var out []string
	for _, line := range strings.Split(string(socketFile), "\n") {
		if a, ok := strings.CutPrefix(strings.TrimSpace(line), "ListenStream="); ok {
			if !strings.Contains(a, ":") {
				a = ":" + a
			}
			out = append(out, a)
		}
	}
	return out
}

// Endpoint is where the installed service answers, as the service sees its
// settings (config.yaml with capivaraflow.env on top), for health checks.
// Only root and the service read those: for anyone else the socket unit says
// where.
func (l Layout) Endpoint(ctx context.Context) string {
	vals, err := l.settings(ctx)
	if err != nil {
		if unit, err := os.ReadFile(l.Socket()); err == nil && len(held(unit)) > 0 {
			return endpoint(held(unit)[0], false)
		}
	}
	return endpoint(net.JoinHostPort(vals["CAPIVARAFLOW_ADDRESS"], vals["CAPIVARAFLOW_PORT"]), vals["CAPIVARAFLOW_TLS_CERT_FILE"] != "")
}

// endpoint is the address to ask on this machine for a server that listens
// on addr.
func endpoint(addr string, tls bool) string {
	host, port, _ := net.SplitHostPort(addr)
	scheme := "http"
	if tls {
		scheme = "https"
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	if port == "" {
		port = "7731"
	}
	return scheme + "://" + net.JoinHostPort(host, port)
}

// Listens gives the addresses the installed service listens on: its own
// port and the public ones for the domains, when they are set.
func (l Layout) Listens(ctx context.Context) ([]string, error) {
	vals, err := l.settings(ctx)
	if err != nil {
		return nil, err
	}
	port := vals["CAPIVARAFLOW_PORT"]
	if port == "" {
		port = "7731"
	}
	out := []string{net.JoinHostPort(vals["CAPIVARAFLOW_ADDRESS"], port)}
	http, https := vals["CAPIVARAFLOW_HTTP_ADDR"], vals["CAPIVARAFLOW_HTTPS_ADDR"]
	if vals["CAPIVARAFLOW_ACME_ENABLED"] == "true" && http == "" && https == "" {
		http, https = ":80", ":443"
	}
	for _, a := range []string{http, https} {
		if a != "" {
			out = append(out, a)
		}
	}
	return out, nil
}
