package native

import (
	"bytes"
	"capivaraflow/internal/netguard"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

func sshCommand() nodes.Node {
	return define(nodes.Descriptor{
		Type: "ssh.command", DisplayName: "SSH: run command", Category: "infra", Icon: "server", Risk: nodes.RiskDestructive,
		Description: "Runs a shell command on a remote host over SSH.",
		Credentials: []string{"ssh"},
		Params: []nodes.ParamSpec{
			{Name: "command", Label: "Command", Type: nodes.TCode, Language: "shell", Required: true, Placeholder: "df -h /"},
			{Name: "host", Label: "Host override", Type: nodes.TString, Description: "Optional: overrides the credential host (e.g. {{ $json.host }})."},
			{Name: "timeout", Advanced: true, Label: "Timeout (seconds)", Type: nodes.TNumber, Default: 120, NoExpr: true},
			{Name: "failOnError", Advanced: true, Label: "Fail on non-zero exit code", Type: nodes.TBoolean, Default: true, NoExpr: true},
			concurrencyParam(),
		},
		AgentHints: `Output per item: {"host","stdout","stderr","exitCode"}. Destructive: the user must approve before you run it. Use the "host" param with an expression to fan out over many hosts (one item per host) and raise "concurrency" to run them in parallel.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		_, cred, err := c.Credential()
		if err != nil {
			return nil, err
		}
		if cred == nil {
			return nil, errors.New("select an SSH credential for this node")
		}
		timeout := time.Duration(intParam(c, "timeout", 120)) * time.Second
		failOnErr, _ := c.Bool("failOnError", 0)
		out, err := perItem(c, intParam(c, "concurrency", 1), func(i int, _ domain.Item) ([]domain.Item, error) {
			cmd, err := c.String("command", i)
			if err != nil {
				return nil, err
			}
			host, _ := c.String("host", i)
			res, err := runSSH(c.Ctx(), cred, host, cmd, timeout)
			if err != nil {
				return nil, err
			}
			c.Audit("infra.ssh.command", str(res["host"]), map[string]any{"command": truncate(cmd, 500), "exitCode": res["exitCode"]})
			if failOnErr && res["exitCode"].(int) != 0 {
				return nil, fmt.Errorf("command exited with %d on %s: %s", res["exitCode"], res["host"], truncate(res["stderr"].(string), 400))
			}
			return []domain.Item{res}, nil
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

func runSSH(ctx context.Context, cred map[string]any, host, command string, timeout time.Duration) (domain.Item, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	client, host, err := dialSSH(ctx, cred, host)
	if err != nil {
		return nil, err
	}
	defer client.Close()
	stdout, stderr, exit, err := sshExec(ctx, client, command, nil)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("command timed out on %s", host)
		}
		return nil, err
	}
	return domain.Item{"host": host, "stdout": stdout, "stderr": stderr, "exitCode": exit}, nil
}

// dialSSH connects with an SSH connection's login; host overrides the
// connection's (host or host:port). It returns the host without the port.
func dialSSH(ctx context.Context, cred map[string]any, host string) (*ssh.Client, string, error) {
	if host == "" {
		host = credString(cred, "host")
	}
	port := credString(cred, "port")
	if port == "" || port == "0" {
		port = "22"
	}
	if strings.Contains(host, ":") {
		if h, p, err := net.SplitHostPort(host); err == nil {
			host, port = h, p
		}
	}
	var auths []ssh.AuthMethod
	if key := credString(cred, "privateKey"); key != "" {
		var signer ssh.Signer
		var err error
		if pass := credString(cred, "passphrase"); pass != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(key), []byte(pass))
		} else {
			signer, err = ssh.ParsePrivateKey([]byte(key))
		}
		if err != nil {
			return nil, host, fmt.Errorf("invalid private key: %w", err)
		}
		auths = append(auths, ssh.PublicKeys(signer))
	}
	if pw := credString(cred, "password"); pw != "" {
		auths = append(auths, ssh.Password(pw))
	}
	hostKeyCb := ssh.InsecureIgnoreHostKey() //nolint:gosec // opt-in verification via hostKey
	if fp := credString(cred, "hostKey"); fp != "" {
		hostKeyCb = func(_ string, _ net.Addr, key ssh.PublicKey) error {
			if ssh.FingerprintSHA256(key) != fp {
				return fmt.Errorf("host key mismatch: got %s", ssh.FingerprintSHA256(key))
			}
			return nil
		}
	}
	cfg := &ssh.ClientConfig{User: credString(cred, "username"), Auth: auths, HostKeyCallback: hostKeyCb, Timeout: 15 * time.Second}
	conn, err := netguard.DialTimeout(15*time.Second)(ctx, "tcp", net.JoinHostPort(host, port))
	if err != nil {
		return nil, host, fmt.Errorf("connect to %s: %w", host, err)
	}
	sc, chans, reqs, err := ssh.NewClientConn(conn, net.JoinHostPort(host, port), cfg)
	if err != nil {
		conn.Close()
		return nil, host, fmt.Errorf("ssh handshake with %s: %w", host, err)
	}
	return ssh.NewClient(sc, chans, reqs), host, nil
}

// sshExec runs one command on an open connection, with stdin when given,
// until it ends or ctx does.
func sshExec(ctx context.Context, client *ssh.Client, command string, stdin []byte) (string, string, int, error) {
	sess, err := client.NewSession()
	if err != nil {
		return "", "", 0, err
	}
	defer sess.Close()
	var stdout, stderr bytes.Buffer
	sess.Stdout, sess.Stderr = &limitWriter{b: &stdout}, &limitWriter{b: &stderr}
	if stdin != nil {
		sess.Stdin = bytes.NewReader(stdin)
	}
	done := make(chan error, 1)
	go func() { done <- sess.Run(command) }()
	exit := 0
	select {
	case err := <-done:
		if err != nil {
			var ee *ssh.ExitError
			if !errors.As(err, &ee) {
				return "", "", 0, err
			}
			exit = ee.ExitStatus()
		}
	case <-ctx.Done():
		_ = sess.Signal(ssh.SIGKILL)
		return "", "", 0, ctx.Err()
	}
	return stdout.String(), stderr.String(), exit, nil
}

type limitWriter struct{ b *bytes.Buffer }

func (w *limitWriter) Write(p []byte) (int, error) {
	if w.b.Len() < 5<<20 {
		w.b.Write(p)
	}
	return len(p), nil
}
