package native

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"llmflow/internal/domain"
	"llmflow/internal/nodes"
	"llmflow/internal/script"
)

func sshCommand() nodes.Node {
	return define(nodes.Descriptor{
		Type: "ssh.command", DisplayName: "SSH: run command", Category: "infra", Icon: "server", Risk: nodes.RiskDestructive,
		Description: "Runs a shell command on a remote host over SSH.",
		Credentials: []string{"ssh"},
		Params: []nodes.ParamSpec{
			{Name: "command", Label: "Command", Type: nodes.TCode, Language: "shell", Required: true, Placeholder: "df -h /"},
			{Name: "host", Label: "Host override", Type: nodes.TString, Description: "Optional: overrides the credential host (e.g. {{ $json.host }})."},
			{Name: "timeout", Label: "Timeout (seconds)", Type: nodes.TNumber, Default: 120, NoExpr: true},
			{Name: "failOnError", Label: "Fail on non-zero exit code", Type: nodes.TBoolean, Default: true, NoExpr: true},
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
			if host == "" {
				host = credString(cred, "host")
			}
			res, err := runSSH(c.Ctx(), cred, host, cmd, timeout)
			if err != nil {
				return nil, err
			}
			c.Audit("infra.ssh.command", host, map[string]any{"command": truncate(cmd, 500), "exitCode": res["exitCode"]})
			if failOnErr && res["exitCode"].(int) != 0 {
				return nil, fmt.Errorf("command exited with %d on %s: %s", res["exitCode"], host, truncate(res["stderr"].(string), 400))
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
			return nil, fmt.Errorf("invalid private key: %w", err)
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
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	d := net.Dialer{Timeout: 15 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, port))
	if err != nil {
		return nil, fmt.Errorf("connect to %s: %w", host, err)
	}
	sc, chans, reqs, err := ssh.NewClientConn(conn, net.JoinHostPort(host, port), cfg)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("ssh handshake with %s: %w", host, err)
	}
	client := ssh.NewClient(sc, chans, reqs)
	defer client.Close()
	sess, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	defer sess.Close()
	var stdout, stderr bytes.Buffer
	sess.Stdout, sess.Stderr = &limitWriter{b: &stdout}, &limitWriter{b: &stderr}
	done := make(chan error, 1)
	go func() { done <- sess.Run(command) }()
	exit := 0
	select {
	case err := <-done:
		if err != nil {
			var ee *ssh.ExitError
			if errors.As(err, &ee) {
				exit = ee.ExitStatus()
			} else {
				return nil, err
			}
		}
	case <-ctx.Done():
		_ = sess.Signal(ssh.SIGKILL)
		return nil, fmt.Errorf("command timed out on %s", host)
	}
	return domain.Item{"host": host, "stdout": stdout.String(), "stderr": stderr.String(), "exitCode": exit}, nil
}

type limitWriter struct{ b *bytes.Buffer }

func (w *limitWriter) Write(p []byte) (int, error) {
	if w.b.Len() < 5<<20 {
		w.b.Write(p)
	}
	return len(p), nil
}

func shellCommand() nodes.Node {
	return define(nodes.Descriptor{
		Type: "shell.command", DisplayName: "Run local command", Category: "infra", Icon: "terminal", Risk: nodes.RiskDestructive,
		Description: "Runs a shell command on the llmflow server. Disabled unless the administrator enables it.",
		Params: []nodes.ParamSpec{
			{Name: "command", Label: "Command", Type: nodes.TCode, Language: "shell", Required: true},
			{Name: "timeout", Label: "Timeout (seconds)", Type: nodes.TNumber, Default: 60, NoExpr: true},
			{Name: "failOnError", Label: "Fail on non-zero exit code", Type: nodes.TBoolean, Default: true, NoExpr: true},
		},
		AgentHints: `Only works when LLMFLOW_ALLOW_LOCAL_SHELL=true. Prefer ssh.command for remote hosts. Output: {"stdout","stderr","exitCode"}.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		if !c.AllowLocalShell() {
			return nil, errors.New("local commands are disabled on this server (set LLMFLOW_ALLOW_LOCAL_SHELL=true to enable)")
		}
		timeout := time.Duration(intParam(c, "timeout", 60)) * time.Second
		failOnErr, _ := c.Bool("failOnError", 0)
		out, err := perItem(c, 1, func(i int, _ domain.Item) ([]domain.Item, error) {
			cmdline, err := c.String("command", i)
			if err != nil {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(c.Ctx(), timeout)
			defer cancel()
			cmd := exec.CommandContext(ctx, "/bin/sh", "-c", cmdline)
			cmd.Env = script.SafeEnv()
			var so, se bytes.Buffer
			cmd.Stdout, cmd.Stderr = &limitWriter{b: &so}, &limitWriter{b: &se}
			err = cmd.Run()
			code := 0
			if err != nil {
				var ee *exec.ExitError
				if !errors.As(err, &ee) {
					return nil, err
				}
				code = ee.ExitCode()
			}
			c.Audit("infra.shell.command", "local", map[string]any{"command": truncate(cmdline, 500), "exitCode": code})
			if failOnErr && code != 0 {
				return nil, fmt.Errorf("command exited with %d: %s", code, truncate(se.String(), 400))
			}
			return []domain.Item{{"stdout": so.String(), "stderr": se.String(), "exitCode": code}}, nil
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

func jenkinsBuild() nodes.Node {
	return define(nodes.Descriptor{
		Type: "jenkins.build", DisplayName: "Jenkins: start build", Product: "Jenkins", Category: "infra", Icon: "hammer", Risk: nodes.RiskWrite,
		Description: "Triggers a Jenkins job, optionally with parameters, and can wait for the result.",
		Credentials: []string{"jenkins"},
		Params: []nodes.ParamSpec{
			{Name: "job", Label: "Job path", Type: nodes.TString, Required: true, Placeholder: "folder/my-job"},
			{Name: "parameters", Label: "Build parameters", Type: nodes.TKeyValue},
			{Name: "wait", Label: "Wait for the build to finish", Type: nodes.TBoolean, Default: true, NoExpr: true},
			{Name: "timeout", Label: "Max wait (minutes)", Type: nodes.TNumber, Default: 30, NoExpr: true},
		},
		AgentHints: `Output: {"job","queueUrl","buildNumber","buildUrl","result"} where result is SUCCESS/FAILURE/ABORTED/UNSTABLE when wait=true.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		_, cred, err := c.Credential()
		if err != nil || cred == nil {
			return nil, errors.New("select a Jenkins credential for this node")
		}
		base := strings.TrimRight(credString(cred, "url"), "/")
		user, token := credString(cred, "username"), credString(cred, "apiToken")
		wait, _ := c.Bool("wait", 0)
		maxWait := time.Duration(intParam(c, "timeout", 30)) * time.Minute
		out, err := perItem(c, 1, func(i int, _ domain.Item) ([]domain.Item, error) {
			job, err := c.String("job", i)
			if err != nil {
				return nil, err
			}
			jobPath := ""
			for _, p := range strings.Split(strings.Trim(job, "/"), "/") {
				jobPath += "/job/" + url.PathEscape(p)
			}
			params := kvList(c, "parameters", i)
			endpoint := base + jobPath + "/build"
			form := url.Values{}
			if len(params) > 0 {
				endpoint = base + jobPath + "/buildWithParameters"
				for _, kv := range params {
					form.Set(kv[0], kv[1])
				}
			}
			req, _ := http.NewRequestWithContext(c.Ctx(), http.MethodPost, endpoint, strings.NewReader(form.Encode()))
			req.SetBasicAuth(user, token)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			resp, err := httpClient.Do(req)
			if err != nil {
				return nil, err
			}
			resp.Body.Close()
			if resp.StatusCode >= 300 {
				return nil, fmt.Errorf("jenkins answered HTTP %d", resp.StatusCode)
			}
			queueURL := resp.Header.Get("Location")
			item := domain.Item{"job": job, "queueUrl": queueURL}
			if !wait || queueURL == "" {
				return []domain.Item{item}, nil
			}
			auth := map[string]string{"Authorization": basicAuth(user, token)}
			deadline := time.Now().Add(maxWait)
			var buildURL string
			for buildURL == "" {
				if time.Now().After(deadline) {
					return nil, errors.New("timed out waiting for the build to start")
				}
				_, q, _, err := doJSON(c.Ctx(), nil, http.MethodGet, strings.TrimRight(queueURL, "/")+"/api/json", auth, nil)
				if err != nil {
					return nil, err
				}
				if m, ok := q.(map[string]any); ok {
					if ex, ok := m["executable"].(map[string]any); ok {
						buildURL, _ = ex["url"].(string)
						item["buildNumber"] = ex["number"]
					}
					if cancelled, _ := m["cancelled"].(bool); cancelled {
						return nil, errors.New("the build was cancelled in the queue")
					}
				}
				if buildURL == "" {
					if err := sleep(c.Ctx(), 3*time.Second); err != nil {
						return nil, err
					}
				}
			}
			item["buildUrl"] = buildURL
			for {
				if time.Now().After(deadline) {
					return nil, errors.New("timed out waiting for the build to finish")
				}
				_, b, _, err := doJSON(c.Ctx(), nil, http.MethodGet, strings.TrimRight(buildURL, "/")+"/api/json", auth, nil)
				if err != nil {
					return nil, err
				}
				if m, ok := b.(map[string]any); ok {
					if building, _ := m["building"].(bool); !building && m["result"] != nil {
						item["result"] = m["result"]
						item["durationMs"] = m["duration"]
						return []domain.Item{item}, nil
					}
				}
				if err := sleep(c.Ctx(), 5*time.Second); err != nil {
					return nil, err
				}
			}
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

func awxLaunch() nodes.Node {
	return define(nodes.Descriptor{
		Type: "awx.launch", DisplayName: "AWX: launch job template", Product: "AWX", Category: "infra", Icon: "workflow", Risk: nodes.RiskDestructive,
		Description: "Launches an AWX / Ansible Automation Platform job template and can wait for it.",
		Credentials: []string{"awx"},
		Params: []nodes.ParamSpec{
			{Name: "templateId", Label: "Job template ID", Type: nodes.TString, Required: true},
			{Name: "extraVars", Label: "Extra vars (JSON)", Type: nodes.TJSON, Placeholder: `{"target": "{{ $json.host }}"}`},
			{Name: "limit", Label: "Limit (hosts)", Type: nodes.TString},
			{Name: "wait", Label: "Wait for the job to finish", Type: nodes.TBoolean, Default: true, NoExpr: true},
			{Name: "includeOutput", Label: "Include job output", Type: nodes.TBoolean, Default: true, NoExpr: true},
			{Name: "timeout", Label: "Max wait (minutes)", Type: nodes.TNumber, Default: 60, NoExpr: true},
		},
		AgentHints: `Output: {"jobId","status","failed","elapsed","url","stdout"}. status is successful/failed/error/canceled when wait=true.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		_, cred, err := c.Credential()
		if err != nil || cred == nil {
			return nil, errors.New("select an AWX credential for this node")
		}
		base := strings.TrimRight(credString(cred, "url"), "/")
		client := httpClient
		if b, _ := strconv.ParseBool(credString(cred, "insecure")); b {
			client = &http.Client{Timeout: 5 * time.Minute, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}} //nolint:gosec // user opt-in
		}
		auth := map[string]string{"Authorization": "Bearer " + credString(cred, "token")}
		wait, _ := c.Bool("wait", 0)
		withOut, _ := c.Bool("includeOutput", 0)
		maxWait := time.Duration(intParam(c, "timeout", 60)) * time.Minute
		out, err := perItem(c, 1, func(i int, _ domain.Item) ([]domain.Item, error) {
			tpl, err := c.String("templateId", i)
			if err != nil {
				return nil, err
			}
			body := map[string]any{}
			if ev, err := c.Param("extraVars", i); err == nil && ev != nil && ev != "" {
				body["extra_vars"] = ev
			}
			if lim, _ := c.String("limit", i); lim != "" {
				body["limit"] = lim
			}
			code, res, _, err := doJSON(c.Ctx(), client, http.MethodPost, base+"/api/v2/job_templates/"+url.PathEscape(tpl)+"/launch/", auth, body)
			if err != nil {
				return nil, err
			}
			if code >= 300 {
				return nil, statusErr(code, res)
			}
			m, _ := res.(map[string]any)
			jobID := fmt.Sprint(m["job"])
			if jobID == "<nil>" {
				jobID = fmt.Sprint(m["id"])
			}
			item := domain.Item{"jobId": jobID, "status": m["status"], "url": base + "/#/jobs/playbook/" + jobID}
			if !wait {
				return []domain.Item{item}, nil
			}
			deadline := time.Now().Add(maxWait)
			for {
				if time.Now().After(deadline) {
					return nil, errors.New("timed out waiting for the AWX job")
				}
				_, j, _, err := doJSON(c.Ctx(), client, http.MethodGet, base+"/api/v2/jobs/"+jobID+"/", auth, nil)
				if err != nil {
					return nil, err
				}
				jm, _ := j.(map[string]any)
				status, _ := jm["status"].(string)
				if status == "successful" || status == "failed" || status == "error" || status == "canceled" {
					item["status"], item["failed"], item["elapsed"] = status, jm["failed"], jm["elapsed"]
					break
				}
				if err := sleep(c.Ctx(), 5*time.Second); err != nil {
					return nil, err
				}
			}
			if withOut {
				req, _ := http.NewRequestWithContext(c.Ctx(), http.MethodGet, base+"/api/v2/jobs/"+jobID+"/stdout/?format=txt", nil)
				req.Header.Set("Authorization", auth["Authorization"])
				if resp, err := client.Do(req); err == nil {
					var buf bytes.Buffer
					_, _ = buf.ReadFrom(&limitReader{r: resp.Body, n: 2 << 20})
					resp.Body.Close()
					item["stdout"] = buf.String()
				}
			}
			return []domain.Item{item}, nil
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}
