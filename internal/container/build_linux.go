package container

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"llmflow/internal/build"
	"llmflow/internal/oci"
)

// BuildRequest is an image build on the built-in engine.
type BuildRequest struct {
	Plan    build.Plan
	Context string            // directory COPY and ADD read from ("" for none)
	Tag     string            // name of the image
	Args    map[string]string // build arguments (ARG)
	NoCache bool
	Network string // network of RUN steps; default host (they usually download)
	// Auth gives the login for a base image's registry.
	Auth func(image string) Auth
	Log  func(line string)
}

// BuildResult is a finished build.
type BuildResult struct {
	Image  oci.Image
	Steps  int
	Cached int
}

// stageState is what a stage has built so far.
type stageState struct {
	layers []string // diff IDs, bottom first
	cfg    oci.ImageConfig
	key    string // cache key of the last step
	args   map[string]string
	shell  []string
}

// Build runs a plan. Every step that changes files becomes a layer whose
// ID is the step's cache key (the previous key, the instruction, its
// inputs and, for COPY, the files' content), so an unchanged step is
// skipped on the next build. RUN steps run in a container on the layers
// so far; what they write (the overlay's upper directory) becomes the
// layer as it is.
func (n *Native) Build(ctx context.Context, r BuildRequest) (BuildResult, error) {
	if len(r.Plan.Stages) == 0 {
		return BuildResult{}, errors.New("nothing to build")
	}
	if r.Log == nil {
		r.Log = func(string) {}
	}
	if r.Network == "" {
		r.Network = NetworkHost
	}
	start := time.Now()
	res := BuildResult{}
	global := map[string]string{}
	for k, v := range r.Plan.Args {
		global[k] = v
		if a, ok := r.Args[k]; ok {
			global[k] = a
		}
	}
	states := make([]stageState, len(r.Plan.Stages))
	for i, stage := range r.Plan.Stages {
		st, err := n.from(ctx, r, stage, states[:i], global)
		if err != nil {
			return res, fmt.Errorf("line %d: %w", stage.Line, err)
		}
		for _, step := range stage.Steps {
			res.Steps++
			cached, err := n.step(ctx, r, &st, step, states[:i], i)
			if err != nil {
				return res, fmt.Errorf("line %d (%s): %w", step.Line, short(step.Text, 60), err)
			}
			if cached {
				res.Cached++
			}
		}
		states[i] = st
	}
	last := states[len(states)-1]
	img, err := n.images.Commit(r.Tag, last.cfg, last.layers)
	if err != nil {
		return res, err
	}
	res.Image = img
	r.Log(fmt.Sprintf("built %s (%s): %d steps, %d from cache, %s", orNone(r.Tag), img.ID[:12], res.Steps, res.Cached, time.Since(start).Round(time.Second)))
	return res, nil
}

func (n *Native) from(ctx context.Context, r BuildRequest, stage build.Stage, earlier []stageState, global map[string]string) (stageState, error) {
	ref := build.Expand(stage.From, global)
	r.Log(fmt.Sprintf("FROM %s", ref))
	if idx, ok := r.Plan.StageIndex(ref, len(earlier)); ok {
		e := earlier[idx]
		e.layers = append([]string{}, e.layers...)
		e.cfg.Config.Env = append([]string{}, e.cfg.Config.Env...)
		e.cfg.Config.Labels = copyMap(e.cfg.Config.Labels)
		e.args = map[string]string{}
		return e, nil
	}
	st := stageState{args: map[string]string{}, shell: []string{"/bin/sh", "-c"}}
	if ref == "scratch" {
		st.key = hashKey("scratch")
		return st, nil
	}
	auth := Auth{}
	if r.Auth != nil {
		auth = r.Auth(ref)
	}
	img, err := n.images.Ensure(ctx, ref, auth, false, func(f string, a ...any) { r.Log("  " + fmt.Sprintf(f, a...)) })
	if err != nil {
		return st, err
	}
	if len(img.Layers) == 0 {
		// Stored before layers were shared: pull it again in layers.
		if img, err = n.images.Pull(ctx, ref, auth, nil); err != nil {
			return st, err
		}
		if len(img.Layers) == 0 {
			return st, fmt.Errorf("image %s has no layers", ref)
		}
	}
	st.layers = append([]string{}, img.Layers...)
	st.cfg = img.Config
	st.cfg.Config.Labels = copyMap(img.Config.Config.Labels)
	st.key = hashKey("from", img.ID)
	return st, nil
}

// step applies one instruction; it reports whether the cache was used.
func (n *Native) step(ctx context.Context, r BuildRequest, st *stageState, s build.Step, earlier []stageState, stage int) (bool, error) {
	vars := envMap(st.cfg.Config.Env)
	for k, v := range st.args {
		if _, set := vars[k]; !set {
			vars[k] = v
		}
	}
	x := func(v string) string { return build.Expand(v, vars) }
	c := &st.cfg.Config
	switch s.Op {
	case "ARG":
		for _, kv := range s.Pairs {
			v := x(kv[1])
			if a, ok := r.Args[kv[0]]; ok {
				v = a
			} else if g, ok := r.Plan.Args[kv[0]]; ok && kv[1] == "" {
				v = g
			}
			st.args[kv[0]] = v
			st.key = hashKey(st.key, "ARG", kv[0], v)
		}
		return false, nil
	case "ENV":
		for _, kv := range s.Pairs {
			v := x(kv[1])
			c.Env = setEnv(c.Env, kv[0], v)
			vars[kv[0]] = v
			st.key = hashKey(st.key, "ENV", kv[0], v)
		}
		return false, nil
	case "LABEL":
		if c.Labels == nil {
			c.Labels = map[string]string{}
		}
		for _, kv := range s.Pairs {
			c.Labels[x(kv[0])] = x(kv[1])
		}
		return false, nil
	case "WORKDIR":
		wd := x(s.Args[0])
		if !path.IsAbs(wd) {
			wd = path.Join(orRoot(c.WorkingDir), wd)
		}
		c.WorkingDir = path.Clean(wd)
		st.key = hashKey(st.key, "WORKDIR", c.WorkingDir)
		return false, nil
	case "USER":
		c.User = x(s.Args[0])
		st.key = hashKey(st.key, "USER", c.User)
		return false, nil
	case "SHELL":
		st.shell = s.Args
		st.key = hashKey(append([]string{st.key, "SHELL"}, s.Args...)...)
		return false, nil
	case "CMD", "ENTRYPOINT":
		argv := s.Args
		if !s.Exec {
			argv = append(append([]string{}, st.shell...), s.Args[0])
		}
		if s.Op == "CMD" {
			c.Cmd = argv
		} else {
			c.Entrypoint = argv
			c.Cmd = nil // as Docker: a new ENTRYPOINT resets CMD
		}
		return false, nil
	case "EXPOSE":
		if c.ExposedPorts == nil {
			c.ExposedPorts = map[string]struct{}{}
		}
		for _, p := range s.Args {
			p = x(p)
			if !strings.Contains(p, "/") {
				p += "/tcp"
			}
			c.ExposedPorts[p] = struct{}{}
		}
		return false, nil
	case "STOPSIGNAL":
		c.StopSignal = x(s.Args[0])
		return false, nil
	case "VOLUME":
		r.Log(fmt.Sprintf("  VOLUME is ignored: give the application a volume instead (line %d)", s.Line))
		return false, nil
	case "RUN":
		return n.run(ctx, r, st, s, vars)
	case "COPY", "ADD":
		return n.copy(ctx, r, st, s, earlier, x)
	}
	return false, fmt.Errorf("%s is not supported", s.Op)
}

// run executes a RUN step in a container on the stage's layers.
func (n *Native) run(ctx context.Context, r BuildRequest, st *stageState, s build.Step, vars map[string]string) (bool, error) {
	argv := s.Args
	if !s.Exec {
		argv = append(append([]string{}, st.shell...), s.Args[0])
	}
	env := envMap(st.cfg.Config.Env)
	for k, v := range st.args {
		if _, set := env[k]; !set {
			env[k] = v // build arguments are visible to RUN, not kept in the image
		}
	}
	mounts, mountKey, err := n.cacheMounts(s.Flags["mount"], vars)
	if err != nil {
		return false, err
	}
	keys := []string{st.key, "RUN", strconv.FormatBool(s.Exec), st.cfg.Config.User, st.cfg.Config.WorkingDir, mountKey}
	keys = append(keys, argv...)
	keys = append(keys, sortedEnv(env)...)
	key := hashKey(keys...)
	diffID := "sha256:" + key
	r.Log("RUN " + short(strings.Join(s.Args, " "), 200))
	if !r.NoCache && n.images.HasLayer(diffID) {
		r.Log("  cached")
		st.layers, st.key = append(st.layers, diffID), key
		return true, nil
	}
	lowers := n.images.LowersOf(st.layers)
	if len(lowers) == 0 {
		return false, errors.New("RUN needs an image with a shell (this stage starts FROM scratch)")
	}
	rootfs := &oci.Image{ID: "build-" + key[:12], Config: st.cfg, Lowers: lowers}
	c, err := n.create(ctx, Spec{Image: "build:" + key[:12], Entrypoint: argv, Env: env, User: st.cfg.Config.User,
		WorkDir: st.cfg.Config.WorkingDir, Hostname: "build", Network: r.Network, Mounts: mounts,
		Labels: map[string]string{"llmflow.build": "1"}, rootfs: rootfs})
	if err != nil {
		return false, err
	}
	defer n.cleanup(c)
	if err := n.start(c); err != nil {
		return false, err
	}
	stopTail := n.tailLogs(c, r.Log)
	select {
	case <-c.done:
	case <-ctx.Done():
		_ = n.kill(c, 0)
		<-c.done
		stopTail()
		return false, ctx.Err()
	}
	stopTail()
	if code := n.snapshot(c).ExitCode; code != 0 {
		msg := fmt.Sprintf("the command failed with exit code %d", code)
		if b, _ := os.ReadFile(filepath.Join(c.dir, "init.log")); len(b) > 0 {
			msg += ": " + strings.TrimSpace(string(b))
		}
		return false, errors.New(msg)
	}
	upper := filepath.Join(c.dir, "upper")
	tidyUpper(upper, lowers, mounts)
	if err := n.images.AdoptLayer(diffID, upper); err != nil {
		return false, err
	}
	st.layers, st.key = append(st.layers, diffID), key
	return false, nil
}

// tailLogs streams a container's output to log while it runs.
func (n *Native) tailLogs(c *native, log func(string)) func() {
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		var off int64
		read := func() {
			f, err := os.Open(filepath.Join(c.dir, "log.jsonl"))
			if err != nil {
				return
			}
			defer f.Close()
			if _, err := f.Seek(off, io.SeekStart); err != nil {
				return
			}
			b, _ := io.ReadAll(f)
			end := strings.LastIndexByte(string(b), '\n')
			if end < 0 {
				return
			}
			off += int64(end + 1)
			for _, line := range strings.Split(string(b[:end]), "\n") {
				var rec logRecord
				if json.Unmarshal([]byte(line), &rec) == nil {
					log("  " + rec.M)
				}
			}
		}
		t := time.NewTicker(300 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-stop:
				read()
				return
			case <-t.C:
				read()
			}
		}
	}()
	return func() { close(stop); <-done }
}

// cacheMounts reads RUN --mount flags. Only cache mounts are supported:
// a directory kept between builds (package downloads), never in the image.
func (n *Native) cacheMounts(spec string, vars map[string]string) ([]Mount, string, error) {
	if spec == "" {
		return nil, "", nil
	}
	var out []Mount
	var keys []string
	for _, m := range strings.Fields(spec) {
		opts := map[string]string{}
		for _, kv := range strings.Split(m, ",") {
			k, v, _ := strings.Cut(kv, "=")
			opts[k] = build.Expand(v, vars)
		}
		if t := opts["type"]; t != "cache" {
			return nil, "", fmt.Errorf("RUN --mount=type=%s is not supported (only type=cache)", t)
		}
		target := opts["target"]
		if target == "" {
			target = opts["dst"]
		}
		if !path.IsAbs(target) {
			return nil, "", errors.New("a cache mount needs an absolute target")
		}
		id := opts["id"]
		if id == "" {
			id = target
		}
		dir := filepath.Join(n.root, "build-cache", hashKey("cache", id)[:16])
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, "", err
		}
		out = append(out, Mount{Source: dir, Target: target})
		keys = append(keys, target)
	}
	return out, strings.Join(keys, ","), nil
}

// tidyUpper removes what the runtime, not the command, put in a RUN
// step's upper directory: mount points and the placeholder /etc files
// that did not exist in the image, when they are empty.
func tidyUpper(upper string, lowers []string, mounts []Mount) {
	inLower := func(p string) bool {
		for _, l := range lowers {
			if q, err := oci.SecureJoin(l, p); err == nil {
				if _, err := os.Lstat(q); err == nil {
					return true
				}
			}
		}
		return false
	}
	paths := []string{"/etc/hostname", "/etc/hosts", "/etc/resolv.conf", "/proc", "/dev", "/sys", "/run", "/tmp"}
	for _, m := range mounts {
		paths = append(paths, m.Target)
	}
	paths = append(paths, "/etc")
	for _, p := range paths {
		q := filepath.Join(upper, p)
		fi, err := os.Lstat(q)
		if err != nil || inLower(p) {
			continue
		}
		if fi.IsDir() {
			if entries, _ := os.ReadDir(q); len(entries) == 0 {
				_ = os.Remove(q)
				// Parents created only for a mount point go too.
				for d := filepath.Dir(q); d != upper; d = filepath.Dir(d) {
					if entries, _ := os.ReadDir(d); len(entries) > 0 || inLower(strings.TrimPrefix(d, upper)) {
						break
					}
					_ = os.Remove(d)
				}
			}
		} else if fi.Mode().IsRegular() && fi.Size() == 0 {
			_ = os.Remove(q)
		}
	}
}

// copy runs COPY and ADD: files of the build context, heredocs, or another
// stage or image (--from).
func (n *Native) copy(ctx context.Context, r BuildRequest, st *stageState, s build.Step, earlier []stageState, x func(string) string) (bool, error) {
	args := make([]string, len(s.Args))
	for i, a := range s.Args {
		args[i] = x(a)
	}
	dest := args[len(args)-1]
	var srcs []string
	for _, a := range args[:len(args)-1] {
		if len(s.Inline) > 0 && strings.HasPrefix(a, "<<") {
			continue // the heredoc itself, in Inline
		}
		srcs = append(srcs, a)
	}
	if !path.IsAbs(dest) {
		d := path.Join(orRoot(st.cfg.Config.WorkingDir), dest)
		if strings.HasSuffix(dest, "/") || dest == "." {
			d += "/"
		}
		dest = d
	}
	// Where sources come from.
	var from []string // lowers of a stage or image
	fromName := x(s.Flags["from"])
	switch {
	case len(s.Inline) > 0:
	case fromName != "":
		if idx, ok := r.Plan.StageIndex(fromName, len(earlier)); ok {
			from = n.images.LowersOf(earlier[idx].layers)
		} else {
			auth := Auth{}
			if r.Auth != nil {
				auth = r.Auth(fromName)
			}
			img, err := n.images.Ensure(ctx, fromName, auth, false, nil)
			if err != nil {
				return false, err
			}
			from = img.Lowers
		}
	default:
		if r.Context == "" {
			return false, fmt.Errorf("%s needs files, and this build has no context", s.Op)
		}
		for _, src := range srcs {
			if strings.Contains(src, "://") {
				return false, fmt.Errorf("%s from a URL is not supported; download it in a RUN step", s.Op)
			}
		}
	}
	tmp, err := n.images.ScratchDir("copy-")
	if err != nil {
		return false, err
	}
	defer n.removeTree(tmp)
	layer := filepath.Join(tmp, "fs")
	if err := os.Mkdir(layer, 0o755); err != nil {
		return false, err
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00%s\x00", st.key, s.Op, dest, s.Flags["chown"], s.Flags["chmod"])
	r.Log(s.Op + " " + short(strings.Join(args, " "), 200))
	many := len(srcs)+len(s.Inline) > 1
	dirDest := strings.HasSuffix(dest, "/") || many
	place := func(name string) string {
		if dirDest {
			return path.Join(dest, name)
		}
		return path.Clean(dest)
	}
	switch {
	case len(s.Inline) > 0:
		names := make([]string, 0, len(s.Inline))
		for k := range s.Inline {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, name := range names {
			target := place(name)
			fmt.Fprintf(h, "inline\x00%s\x00%s\x00", target, s.Inline[name])
			if err := writeIn(layer, target, []byte(s.Inline[name]), 0o644); err != nil {
				return false, err
			}
		}
	case from != nil:
		for _, src := range srcs {
			fmt.Fprintf(h, "from\x00%s\x00%s\x00", strings.Join(from, ":"), src)
			if err := copyMerged(from, path.Clean("/"+src), layer, dest, dirDest); err != nil {
				return false, err
			}
		}
	default:
		for _, src := range srcs {
			matches, err := contextMatches(r.Context, src)
			if err != nil {
				return false, err
			}
			for _, m := range matches {
				rel, _ := filepath.Rel(r.Context, m)
				fi, err := os.Lstat(m)
				if err != nil {
					return false, err
				}
				target := place(filepath.Base(m))
				if fi.IsDir() {
					target = dest // a folder's contents go into the destination
					if !dirDest && len(matches) == 1 {
						target = path.Clean(dest)
					}
				} else if len(matches) > 1 {
					target = path.Join(dest, filepath.Base(m))
				}
				if s.Op == "ADD" && !fi.IsDir() && isArchive(m) {
					if err := hashTree(h, m, rel); err != nil {
						return false, err
					}
					if err := extractInto(layer, dest, m); err != nil {
						return false, err
					}
					continue
				}
				if err := hashTree(h, m, rel); err != nil {
					return false, err
				}
				if err := copyTree(m, filepath.Join(layer, filepath.FromSlash(target))); err != nil {
					return false, err
				}
			}
		}
	}
	key := hex.EncodeToString(h.Sum(nil))
	diffID := "sha256:" + key
	if !r.NoCache && n.images.HasLayer(diffID) {
		r.Log("  cached")
		st.layers, st.key = append(st.layers, diffID), key
		return true, nil
	}
	if mode := s.Flags["chmod"]; mode != "" {
		m, err := strconv.ParseUint(mode, 8, 32)
		if err != nil {
			return false, fmt.Errorf("--chmod=%s is not an octal mode", mode)
		}
		_ = filepath.Walk(layer, func(p string, fi os.FileInfo, err error) error {
			if err == nil && p != layer && fi.Mode()&os.ModeSymlink == 0 {
				_ = os.Chmod(p, os.FileMode(m))
			}
			return nil
		})
	}
	if owner := s.Flags["chown"]; owner != "" {
		if err := n.chownLayer(layer, owner, n.images.LowersOf(st.layers)); err != nil {
			return false, err
		}
	}
	if err := n.images.AdoptLayer(diffID, layer); err != nil {
		return false, err
	}
	st.layers, st.key = append(st.layers, diffID), key
	return false, nil
}

// chownLayer gives the files of a COPY layer an owner of the image.
func (n *Native) chownLayer(layer, owner string, lowers []string) error {
	if !n.ids.Multi() {
		return nil // a single user: everything is root's anyway
	}
	uid, gid, err := resolveUser(lowers, owner)
	if err != nil {
		return err
	}
	return n.ids.helper(helperChown, fmt.Sprintf("%d:%d:%s", uid, gid, layer), 0, 10*time.Minute)
}

// contextMatches resolves a COPY source (glob allowed) inside the context.
func contextMatches(root, src string) ([]string, error) {
	p, err := oci.SecureJoin(root, src)
	if err != nil {
		return nil, err
	}
	matches, err := filepath.Glob(p)
	if err != nil {
		return nil, err
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("%s is not in the build context", src)
	}
	for _, m := range matches {
		if rel, err := filepath.Rel(root, m); err != nil || strings.HasPrefix(rel, "..") {
			return nil, fmt.Errorf("%s is outside the build context", src)
		}
	}
	sort.Strings(matches)
	return matches, nil
}

// hashTree adds a file or folder's names, modes and contents to h.
func hashTree(h io.Writer, p, rel string) error {
	return filepath.Walk(p, func(q string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		r, _ := filepath.Rel(p, q)
		fmt.Fprintf(h, "%s/%s\x00%o\x00", rel, r, fi.Mode())
		switch {
		case fi.Mode()&os.ModeSymlink != 0:
			t, _ := os.Readlink(q)
			fmt.Fprintf(h, "%s\x00", t)
		case fi.Mode().IsRegular():
			f, err := os.Open(q)
			if err != nil {
				return err
			}
			_, err = io.Copy(h, f)
			f.Close()
			return err
		}
		return nil
	})
}

// copyTree copies a file or folder (symlinks as links) to dst.
func copyTree(src, dst string) error {
	return filepath.Walk(src, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		switch {
		case fi.IsDir():
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			return os.Chmod(target, fi.Mode().Perm()|0o700)
		case fi.Mode()&os.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			return os.Symlink(link, target)
		case fi.Mode().IsRegular():
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			return copyRegular(p, target, fi.Mode().Perm())
		}
		return nil
	})
}

func copyRegular(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	_ = os.Remove(dst)
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func writeIn(layer, p string, body []byte, mode os.FileMode) error {
	target := filepath.Join(layer, filepath.FromSlash(path.Clean("/"+p)))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	return os.WriteFile(target, body, mode)
}

func isArchive(p string) bool {
	for _, ext := range []string{".tar", ".tar.gz", ".tgz"} {
		if strings.HasSuffix(strings.ToLower(p), ext) {
			return true
		}
	}
	return false
}

// extractInto unpacks a tar (ADD of an archive) into dest of the layer.
func extractInto(layer, dest, archive string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	dir := filepath.Join(layer, filepath.FromSlash(path.Clean("/"+dest)))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return oci.ApplyDiff(dir, f, "", false, nil)
}

// copyMerged copies src as the stacked layers (top first) show it: the
// top-most entry wins, whiteouts hide, opaque directories stop the search.
func copyMerged(lowers []string, src, layer, dest string, dirDest bool) error {
	var top string
	for _, l := range lowers {
		q, err := oci.SecureJoin(l, src)
		if err != nil {
			return err
		}
		if fi, err := os.Lstat(q); err == nil {
			if isWhiteout(fi) {
				break
			}
			top = q
			if !fi.IsDir() {
				target := path.Clean(dest)
				if dirDest {
					target = path.Join(dest, path.Base(src))
				}
				return copyTree(q, filepath.Join(layer, filepath.FromSlash(target)))
			}
			break
		}
	}
	if top == "" {
		return fmt.Errorf("%s does not exist in the source", src)
	}
	// A directory: merge it from every layer, bottom first, so upper
	// layers overwrite; stop below an opaque one.
	var stack []string
	for _, l := range lowers {
		q, _ := oci.SecureJoin(l, src)
		fi, err := os.Lstat(q)
		if err != nil {
			continue
		}
		if !fi.IsDir() {
			break
		}
		stack = append(stack, q)
		if isOpaque(q) {
			break
		}
	}
	target := filepath.Join(layer, filepath.FromSlash(path.Clean(dest)))
	for i := len(stack) - 1; i >= 0; i-- {
		err := filepath.Walk(stack[i], func(p string, fi os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(stack[i], p)
			t := filepath.Join(target, rel)
			if isWhiteout(fi) {
				_ = os.RemoveAll(t)
				return nil
			}
			if fi.IsDir() && rel != "." && isOpaque(p) {
				_ = os.RemoveAll(t)
			}
			switch {
			case fi.IsDir():
				return os.MkdirAll(t, 0o755)
			case fi.Mode()&os.ModeSymlink != 0:
				link, _ := os.Readlink(p)
				_ = os.RemoveAll(t)
				return os.Symlink(link, t)
			case fi.Mode().IsRegular():
				return copyRegular(p, t, fi.Mode().Perm())
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func isWhiteout(fi os.FileInfo) bool {
	if fi.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Rdev == 0
}

func isOpaque(dir string) bool {
	b := make([]byte, 4)
	n, err := syscall.Getxattr(dir, "user.overlay.opaque", b)
	return err == nil && string(b[:n]) == "y"
}

// chownTree (helper mode, inside the namespace) sets a layer's owners.
func chownTree(arg string) error {
	parts := strings.SplitN(arg, ":", 3)
	if len(parts) != 3 {
		return fmt.Errorf("bad chown argument")
	}
	uid, err1 := strconv.Atoi(parts[0])
	gid, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || !filepath.IsAbs(parts[2]) {
		return fmt.Errorf("bad chown argument")
	}
	root := parts[2]
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root {
			return err
		}
		return os.Lchown(p, uid, gid)
	})
}

func envMap(env []string) map[string]string {
	m := map[string]string{}
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			m[k] = v
		}
	}
	return m
}

func setEnv(env []string, k, v string) []string {
	for i, kv := range env {
		if strings.HasPrefix(kv, k+"=") {
			env[i] = k + "=" + v
			return env
		}
	}
	return append(env, k+"="+v)
}

func sortedEnv(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k, v := range m {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}

func hashKey(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func copyMap(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func orRoot(s string) string {
	if s == "" {
		return "/"
	}
	return s
}

func orNone(s string) string {
	if s == "" {
		return "(no name)"
	}
	return s
}

func short(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
