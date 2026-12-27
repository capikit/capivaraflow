package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"unicode/utf8"

	"capivaraflow/internal/build"
	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/oci"
	"capivaraflow/internal/runconfig"
)

// Images capivaraflow builds (image definitions) and the server's image list.

// nativeEngine returns the built-in engine, which pulls, builds and
// removes images.
func (s *Server) nativeEngine(w http.ResponseWriter, r *http.Request) (*container.Native, bool) {
	n, ok := s.Containers.(*container.Native)
	if !ok || n == nil {
		writeError(w, http.StatusConflict, "unavailable", "this needs capivaraflow's built-in container engine")
		return nil, false
	}
	return n, true
}

// registryConfig reads the workspace's registry logins; nil (anonymous
// pulls) when the server has no infrastructure layer.
func (s *Server) registryConfig() *runconfig.Resolver {
	if s.Infra == nil {
		return nil
	}
	return s.Infra.Config
}

// buildUpload builds an image from an uploaded context, like "docker
// build": the body is a multipart form with "context" (a tar, optionally
// gzip) and "dockerfile" or "recipe", plus "name" and "args" (JSON). The
// build's output streams back as text lines; the last line is
// "result: ok <image id>" or "result: error <message>".
func (s *Server) buildUpload(w http.ResponseWriter, r *http.Request) {
	n, ok := s.nativeEngine(w, r)
	if !ok {
		return
	}
	limit := s.Infra.Supply().BuildContextLimit()
	// The context plus room for the form's other fields (Dockerfile, args).
	r.Body = http.MaxBytesReader(w, r.Body, limit+8<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", fmt.Sprintf("the build context is larger than %d MB (containers.build_context_max_mb)", limit>>20))
			return
		}
		s.fail(w, r, domain.Invalid("context", "send a multipart form: "+err.Error()))
		return
	}
	def := domain.ImageBuild{Name: r.FormValue("name"), Dockerfile: r.FormValue("dockerfile"), Recipe: r.FormValue("recipe"), WorkspaceID: wsID(r)}
	if a := r.FormValue("args"); a != "" {
		if err := json.Unmarshal([]byte(a), &def.Args); err != nil {
			s.fail(w, r, domain.Invalid("args", "args must be a JSON object"))
			return
		}
	}
	if err := def.Normalize(); err != nil {
		s.fail(w, r, err)
		return
	}
	// The name may not be another workspace's image.
	if owner, err := s.Store.ImageBuildOwner(r.Context(), def.Name); err == nil && owner != def.WorkspaceID {
		s.fail(w, r, domain.Invalid("name", fmt.Sprintf("another workspace already builds an image named %s", def.Name)))
		return
	}
	var plan build.Plan
	var err error
	if def.Recipe != "" {
		plan, _, err = build.ParseRecipe([]byte(def.Recipe))
	} else {
		plan, err = build.ParseDockerfile([]byte(def.Dockerfile))
	}
	if err != nil {
		s.fail(w, r, domain.Invalid("dockerfile", err.Error()))
		return
	}
	dir := ""
	if f, _, err := r.FormFile("context"); err == nil {
		defer f.Close()
		tmp, err := n.ImageStore().ScratchDir("context-")
		if err != nil {
			s.fail(w, r, err)
			return
		}
		defer os.RemoveAll(tmp)
		if err := oci.UnpackLimited(tmp, f, limit); err != nil {
			if errors.Is(err, oci.ErrTooLarge) {
				writeError(w, http.StatusRequestEntityTooLarge, "too_large", fmt.Sprintf("the build context unpacks to more than %d MB (containers.build_context_max_mb)", limit>>20))
				return
			}
			s.fail(w, r, domain.Invalid("context", "the context is not a tar archive: "+err.Error()))
			return
		}
		dir = tmp
	} else if !errors.Is(err, http.ErrMissingFile) {
		s.fail(w, r, domain.Invalid("context", err.Error()))
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "image.build", Target: def.Name, TargetName: def.Tag(), Details: map[string]any{"upload": true}})
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	fl, _ := w.(http.Flusher)
	write := func(line string) {
		_, _ = io.WriteString(w, line+"\n")
		if fl != nil {
			fl.Flush()
		}
	}
	logins := s.registryConfig().BuildLogins(r.Context(), wsID(r)) // base images from private registries
	res, err := n.Build(r.Context(), container.BuildRequest{Plan: plan, Context: dir, Tag: def.Tag(), Args: def.Args,
		NoCache: r.FormValue("nocache") == "1", Scope: wsID(r), Auth: logins.Auth, Log: write})
	if err != nil {
		err = logins.Explain(err)
		write("result: error " + strings.ReplaceAll(err.Error(), "\n", " "))
		return
	}
	write(fmt.Sprintf("result: ok %s %s", res.Image.ID, def.Tag()))
}

type networkView struct {
	Name       string           `json:"name"`
	Subnet     string           `json:"subnet,omitempty"`
	Containers []networkMemberV `json:"containers"`
}

type networkMemberV struct {
	Name  string `json:"name"`
	IP    string `json:"ip,omitempty"`
	State string `json:"state"`
}

// ndjsonWriter sends what a command writes as JSON lines, one per write:
// {"stream","text"}, or {"stream","base64"} for what is not text.
type ndjsonWriter struct {
	mu     *sync.Mutex
	w      http.ResponseWriter
	stream string
	rest   []byte // the first bytes of a letter whose others are to come
}

func (n *ndjsonWriter) Write(p []byte) (int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	data := append(n.rest, p...)
	whole := len(data)
	for i := len(data) - 1; i >= max(0, len(data)-utf8.UTFMax); i-- {
		if utf8.RuneStart(data[i]) {
			if !utf8.FullRune(data[i:]) {
				whole = i
			}
			break
		}
	}
	n.rest = bytes.Clone(data[whole:])
	return len(p), n.send(data[:whole])
}

func (n *ndjsonWriter) send(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	line := map[string]string{"stream": n.stream, "text": string(data)}
	if !utf8.Valid(data) {
		line = map[string]string{"stream": n.stream, "base64": base64.StdEncoding.EncodeToString(data)}
	}
	b, _ := json.Marshal(line)
	_, err := n.w.Write(append(b, '\n'))
	if f, ok := n.w.(http.Flusher); ok {
		f.Flush()
	}
	return err
}

// execContainer runs a command in a running container of the workspace.
// The answer is JSON lines (see ndjsonWriter) as the command writes, then
// {"exitCode"} or {"error"}.
func (s *Server) execContainer(w http.ResponseWriter, r *http.Request) {
	info, ok := s.loadContainer(w, r)
	if !ok {
		return
	}
	s.execInto(w, r, info.ID, "container", info.Name)
}

// execInto runs a command in a container and streams its output as JSON
// lines; kind and name are what the audit log names.
func (s *Server) execInto(w http.ResponseWriter, r *http.Request, id, kind, name string) {
	ex, ok := s.Containers.(container.Execer)
	if !ok {
		writeError(w, http.StatusConflict, "unavailable", "this container engine cannot run commands in containers")
		return
	}
	var in struct {
		Cmd     []string          `json:"cmd"`
		Env     map[string]string `json:"env"`
		WorkDir string            `json:"workDir"`
		User    string            `json:"user"`
		Stdin   *string           `json:"stdin"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
	if !decode(w, r, &in) {
		return
	}
	if len(in.Cmd) == 0 {
		s.fail(w, r, domain.Invalid("cmd", "give the command to run"))
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "infra." + kind + ".exec", Target: name, TargetName: name,
		Details: map[string]any{"cmd": strings.Join(in.Cmd, " ")}})
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(http.StatusOK)
	var mu sync.Mutex
	stdout, stderr := &ndjsonWriter{mu: &mu, w: w, stream: "stdout"}, &ndjsonWriter{mu: &mu, w: w, stream: "stderr"}
	spec := container.ExecSpec{Cmd: in.Cmd, Env: in.Env, WorkDir: in.WorkDir, User: in.User, Stdout: stdout, Stderr: stderr}
	if in.Stdin != nil {
		spec.Stdin = strings.NewReader(*in.Stdin)
	}
	code, err := ex.Exec(r.Context(), id, spec)
	mu.Lock()
	defer mu.Unlock()
	_, _ = stdout.send(stdout.rest), stderr.send(stderr.rest)
	end := map[string]any{"exitCode": code}
	if err != nil {
		end = map[string]any{"error": err.Error()}
	}
	b, _ := json.Marshal(end)
	_, _ = w.Write(append(b, '\n'))
}
