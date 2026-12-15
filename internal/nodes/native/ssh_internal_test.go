package native

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net"
	"os/exec"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// testSSHServer answers "exec" requests by running them in a local shell.
func testSSHServer(t *testing.T) (addr string, cred map[string]any) {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		if string(p) != "test-only" {
			return nil, io.EOF
		}
		return nil, nil
	}}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				sc, chans, reqs, err := ssh.NewServerConn(conn, cfg)
				if err != nil {
					return
				}
				defer sc.Close()
				go ssh.DiscardRequests(reqs)
				for nc := range chans {
					ch, creqs, err := nc.Accept()
					if err != nil {
						continue
					}
					go func() {
						defer ch.Close()
						for r := range creqs {
							if r.Type != "exec" {
								r.Reply(false, nil)
								continue
							}
							var p struct{ Command string }
							ssh.Unmarshal(r.Payload, &p)
							r.Reply(true, nil)
							cmd := exec.Command("sh", "-c", p.Command)
							cmd.Stdin, cmd.Stdout, cmd.Stderr = ch, ch, ch.Stderr()
							code := 0
							if err := cmd.Run(); err != nil {
								code = cmd.ProcessState.ExitCode()
							}
							ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{uint32(code)}))
							return
						}
					}()
				}
			}()
		}
	}()
	return ln.Addr().String(), map[string]any{"host": ln.Addr().String(), "username": "u", "password": "test-only",
		"hostKey": ssh.FingerprintSHA256(signer.PublicKey())}
}

func TestSSHCommandAndStdin(t *testing.T) {
	_, cred := testSSHServer(t)
	res, err := runSSH(context.Background(), cred, "", "echo hi; exit 3", 10*time.Second)
	if err != nil || res["stdout"] != "hi\n" || res["exitCode"] != 3 {
		t.Fatalf("%v %v", res, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client, _, err := dialSSH(ctx, cred, "")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	// A module travels on standard input and answers on the last line.
	script := moduleScript(map[string]string{"V": `it's "here" $HOME`}, true, `change created; note "$V"`)
	so, se, exit, err := sshExec(ctx, client, "sh -s", []byte(script))
	if err != nil {
		t.Fatal(err)
	}
	changed, action, detail, _, err := moduleResult(so, se, exit)
	if err != nil || !changed || action != "created" || detail != `it's "here" $HOME` {
		t.Fatalf("%v %s %q %v", changed, action, detail, err)
	}
	cred["hostKey"] = "SHA256:wrong"
	if _, err := runSSH(context.Background(), cred, "", "true", 5*time.Second); err == nil || !strings.Contains(err.Error(), "host key") {
		t.Fatalf("wrong host key accepted: %v", err)
	}
}
