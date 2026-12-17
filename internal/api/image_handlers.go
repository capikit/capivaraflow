package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/build"
	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra"
	"capivaraflow/internal/oci"
	"capivaraflow/internal/runconfig"
)

// Images capivaraflow builds (image definitions) and the server's image list.

func (s *Server) listImageBuilds(w http.ResponseWriter, r *http.Request) {
	project, all, err := s.projectFilter(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	list, err := s.Infra.Images(r.Context(), wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, inProject(list, project, all, func(x domain.ImageBuild) string { return x.ProjectID }))
}

func (s *Server) getImageBuild(w http.ResponseWriter, r *http.Request) {
	b, err := s.Infra.Image(r.Context(), wsID(r), chi.URLParam(r, "name"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

// buildImage builds a definition again (?nocache=1 runs every step).
func (s *Server) buildImage(w http.ResponseWriter, r *http.Request) {
	b, err := s.Infra.StartBuild(r.Context(), wsID(r), chi.URLParam(r, "name"), r.URL.Query().Get("nocache") == "1")
	if err != nil {
		s.fail(w, r, domain.Invalid("name", err.Error()))
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "image.build", Target: b.ID, TargetName: b.Name})
	writeJSON(w, http.StatusAccepted, b)
}

func (s *Server) stopImageBuild(w http.ResponseWriter, r *http.Request) {
	if err := s.Infra.StopBuild(r.Context(), wsID(r), chi.URLParam(r, "name")); err != nil {
		s.fail(w, r, domain.Invalid("name", err.Error()))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteImageBuild(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if err := s.Infra.DeleteImage(r.Context(), wsID(r), name); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "image.delete", Target: name, TargetName: name})
	w.WriteHeader(http.StatusNoContent)
}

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

// pullImage downloads an image ({"image": "nginx:1.27"}).
func (s *Server) pullImage(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Image string `json:"image"`
	}
	if !decode(w, r, &in) {
		return
	}
	if s.Containers == nil {
		writeError(w, http.StatusConflict, "unavailable", "containers are unavailable on this server")
		return
	}
	in.Image = strings.TrimSpace(in.Image)
	// The workspace's registry connection for the image's registry, if any.
	login, err := s.registryConfig().RegistryLogin(r.Context(), wsID(r), in.Image, "")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.Containers.EnsureImage(r.Context(), in.Image, login.Auth, true, nil); err != nil {
		s.fail(w, r, domain.Invalid("image", runconfig.ExplainPull(err, login).Error()))
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "image.pull", Target: in.Image, TargetName: in.Image})
	writeJSON(w, http.StatusOK, map[string]string{"image": in.Image})
}

// removeImage deletes an image from the server. Images are shared by every
// workspace, so only instance administrators remove them.
func (s *Server) removeImage(w http.ResponseWriter, r *http.Request) {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only instance administrators remove images: every workspace shares them")
		return
	}
	if s.Containers == nil {
		s.fail(w, r, domain.ErrNotFound)
		return
	}
	ref := r.URL.Query().Get("image")
	if err := s.Containers.RemoveImage(r.Context(), ref); err != nil {
		s.fail(w, r, domain.Invalid("image", err.Error()))
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "image.remove", Target: ref, TargetName: ref})
	w.WriteHeader(http.StatusNoContent)
}

// pruneImages removes every image no container uses and no application,
// job or image definition (of any workspace) names. Like removing one
// image, it is for instance administrators: images are shared.
func (s *Server) pruneImages(w http.ResponseWriter, r *http.Request) {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only instance administrators remove images: every workspace shares them")
		return
	}
	res, err := s.Infra.PruneImages(r.Context(), true)
	if errors.Is(err, infra.ErrNoImageGC) {
		writeError(w, http.StatusConflict, "unavailable", err.Error())
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	removed := make([]string, 0, len(res.Removed))
	for _, im := range res.Removed {
		removed = append(removed, im.ID)
	}
	s.auditEvent(r, domain.AuditEvent{Action: "image.prune", Target: "images", TargetName: fmt.Sprintf("%d images", len(removed)),
		Details: map[string]any{"removed": removed, "freedMb": res.FreedMB}})
	writeJSON(w, http.StatusOK, res)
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
	limit := s.Infra.BuildContextLimit()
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

// listNetworks shows the networks the workspace's containers are on.
func (s *Server) listNetworks(w http.ResponseWriter, r *http.Request) {
	out := []networkView{}
	if s.Containers == nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	list, err := s.Containers.List(r.Context(), map[string]string{container.LabelManaged: "true", container.LabelWorkspace: wsID(r)}, true)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	idx := map[string]int{}
	own := container.WorkspaceNetwork(wsID(r))
	add := func(name string) int {
		if i, ok := idx[name]; ok {
			return i
		}
		v := networkView{Name: name, Containers: []networkMemberV{}}
		if n, ok := s.Containers.(*container.Native); ok {
			v.Subnet = n.NetworkSubnet(name)
		}
		idx[name] = len(out)
		out = append(out, v)
		return idx[name]
	}
	add(own)
	for _, c := range list {
		if c.Network == "" || c.Network == container.NetworkNone || c.Network == container.NetworkHost {
			continue
		}
		i := add(c.Network)
		out[i].Containers = append(out[i].Containers, networkMemberV{Name: c.Name, IP: c.IP, State: c.State})
	}
	writeJSON(w, http.StatusOK, out)
}

// ndjsonWriter sends what a command writes as JSON lines, one per write.
type ndjsonWriter struct {
	mu     *sync.Mutex
	w      http.ResponseWriter
	stream string
}

func (n ndjsonWriter) Write(p []byte) (int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	b, _ := json.Marshal(map[string]string{"stream": n.stream, "text": string(p)})
	if _, err := n.w.Write(append(b, '\n')); err != nil {
		return 0, err
	}
	if f, ok := n.w.(http.Flusher); ok {
		f.Flush()
	}
	return len(p), nil
}

// execContainer runs a command in a running container of the workspace.
// The answer is JSON lines: {"stream","text"} as the command writes, then
// {"exitCode"} or {"error"}.
func (s *Server) execContainer(w http.ResponseWriter, r *http.Request) {
	info, ok := s.loadContainer(w, r)
	if !ok {
		return
	}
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
	s.auditEvent(r, domain.AuditEvent{Action: "infra.container.exec", Target: info.Name, TargetName: info.Name,
		Details: map[string]any{"cmd": strings.Join(in.Cmd, " ")}})
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(http.StatusOK)
	var mu sync.Mutex
	spec := container.ExecSpec{Cmd: in.Cmd, Env: in.Env, WorkDir: in.WorkDir, User: in.User,
		Stdout: ndjsonWriter{&mu, w, "stdout"}, Stderr: ndjsonWriter{&mu, w, "stderr"}}
	if in.Stdin != nil {
		spec.Stdin = strings.NewReader(*in.Stdin)
	}
	code, err := ex.Exec(r.Context(), info.ID, spec)
	mu.Lock()
	defer mu.Unlock()
	end := map[string]any{"exitCode": code}
	if err != nil {
		end = map[string]any{"error": err.Error()}
	}
	b, _ := json.Marshal(end)
	_, _ = w.Write(append(b, '\n'))
}

// saveImageBuild creates (POST) or replaces (PUT /image-builds/{name}) an
// image definition; a new or changed definition builds in the background.
func (s *Server) saveImageBuild(w http.ResponseWriter, r *http.Request) {
	var in domain.ImageBuild
	if !decode(w, r, &in) {
		return
	}
	if name := chi.URLParam(r, "name"); name != "" {
		in.Name = name
	}
	def := domain.ImageBuild{Name: in.Name, ProjectID: in.ProjectID, Recipe: in.Recipe, Dockerfile: in.Dockerfile,
		Context: in.Context, Args: in.Args, WorkspaceID: wsID(r), CreatedBy: userFrom(r).ID}
	if err := def.Normalize(); err != nil {
		s.fail(w, r, err)
		return
	}
	if def.Recipe != "" {
		if _, _, err := build.ParseRecipe([]byte(def.Recipe)); err != nil {
			s.fail(w, r, domain.Invalid("recipe", err.Error()))
			return
		}
	} else if def.FromContext() {
		// Read and checked when it is built: the file may not be there yet.
	} else if _, err := build.ParseDockerfile([]byte(def.Dockerfile)); err != nil {
		s.fail(w, r, domain.Invalid("dockerfile", err.Error()))
		return
	}
	saved, err := s.Infra.SaveImage(r.Context(), def)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "image.save", Target: saved.ID, TargetName: saved.Name, ProjectID: saved.ProjectID})
	writeJSON(w, http.StatusOK, saved)
}
