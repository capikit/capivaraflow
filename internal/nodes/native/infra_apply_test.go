package native

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/nodes"
)

// applyCtx is infraCtx with a volume, what applies files and the images of
// the workspace. It keeps what the step says.
type applyCtx struct {
	*infraCtx
	files  nodes.Files
	images fakeBuilds
	said   []string
}

func (c *applyCtx) Files() (nodes.Files, error) {
	if c.files == nil {
		return nil, errors.New("files cannot be applied on this server")
	}
	return c.files, nil
}
func (c *applyCtx) Images() (nodes.Images, error) {
	if c.images == nil {
		return nil, errors.New("no images here")
	}
	return c.images, nil
}
func (c *applyCtx) Log(f string, args ...any) { c.said = append(c.said, fmt.Sprintf(f, args...)) }

// fakeFiles answers what applying did, and keeps what it was given.
type fakeFiles struct {
	done  []nodes.Applied
	err   error
	given [][]nodes.File
	opts  []nodes.FilesOpts
}

func (f *fakeFiles) Apply(_ context.Context, files []nodes.File, opt nodes.FilesOpts) ([]nodes.Applied, error) {
	f.given, f.opts = append(f.given, files), append(f.opts, opt)
	return f.done, f.err
}

func (f *fakeFiles) names() []string {
	var out []string
	for _, files := range f.given {
		for _, x := range files {
			out = append(out, x.Name)
		}
	}
	return out
}

// fakeBuilds are the workspace's image definitions; a build ends at once.
type fakeBuilds map[string]*domain.ImageBuild

func (b fakeBuilds) Image(_ context.Context, _, name string) (domain.ImageBuild, error) {
	if def := b[name]; def != nil {
		return *def, nil
	}
	return domain.ImageBuild{}, domain.ErrNotFound
}
func (b fakeBuilds) StartBuild(_ context.Context, _, name string, _ bool) (domain.ImageBuild, error) {
	b[name].Steps++
	b[name].Status = "ready"
	return *b[name], nil
}
func (b fakeBuilds) StopBuild(context.Context, string, string) error { return nil }

// newApply is the step with a volume shop-src that holds files.
func newApply(t *testing.T, params map[string]any, files map[string]string, items ...domain.Item) (nodes.Node, *applyCtx, *fakeInfra, *fakeFiles) {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		at := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	n := infraNode(t, nodes.ApplyFiles)
	in := &fakeInfra{volumes: map[string]string{"shop-src": dir}, objs: map[string]resource.Object{}}
	f := &fakeFiles{done: []nodes.Applied{{File: "shop.yaml", Kind: "volume", Name: "data", Action: "unchanged"}}}
	if params["volume"] == nil {
		params["volume"] = "shop-src"
	}
	return n, &applyCtx{infraCtx: newInfraCtx(n, in, params, items...), files: f}, in, f
}

// The step reads the YAML files directly in its folder, by name, or the one
// file it is given.
func TestApplyFilesReadsTheFolder(t *testing.T) {
	files := map[string]string{
		"src/deploy/shop.yaml": "kind: container", "src/deploy/a.YML": "kind: volume", "src/deploy/.hidden.yaml": "x", "src/deploy/readme.md": "x",
		"src/deploy/more/other.yaml": "x", "src/deploy/dir.yaml/file.yaml": "x", "src/app.yaml": "x", "top.yml": "x",
	}
	for _, c := range []struct {
		folder any
		want   []string
	}{
		{nil, []string{"a.YML", "shop.yaml"}},
		{" /src/deploy/ ", []string{"a.YML", "shop.yaml"}},
		{"src/deploy/shop.yaml", []string{"shop.yaml"}},
		{"src/deploy/more", []string{"other.yaml"}},
		{"{{ $json.folder }}/deploy", []string{"a.YML", "shop.yaml"}},
		{"", []string{"top.yml"}},
	} {
		params := map[string]any{"secrets": "Shop-DB, mail\tkeys"}
		if c.folder != nil {
			params["folder"] = c.folder
		}
		n, ctx, _, f := newApply(t, params, files, domain.Item{"folder": "src"})
		if _, err := n.Execute(ctx); err != nil {
			t.Fatalf("%v: %v", c.folder, err)
		}
		if got := f.names(); !slices.Equal(got, c.want) {
			t.Errorf("%v: read %v, want %v", c.folder, got, c.want)
		}
		if o := f.opts[0]; o.DryRun || !slices.Equal(o.Secrets, []string{"shop-db", "mail", "keys"}) {
			t.Errorf("%v: options %+v", c.folder, o)
		}
	}
	n, ctx, _, f := newApply(t, map[string]any{"folder": "src/deploy/shop.yaml"}, files)
	if _, err := n.Execute(ctx); err != nil || string(f.given[0][0].Data) != "kind: container" {
		t.Errorf("the file read: %q %v", f.given, err)
	}
}

// Nothing outside the folder is read, nor what is not a file.
func TestApplyFilesStaysInTheFolder(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "outside.yaml")
	if err := os.WriteFile(outside, []byte("kind: volume"), 0o644); err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("#", applyMaxFile+1)
	many := map[string]string{}
	for i := range applyMaxFiles + 1 {
		many[fmt.Sprintf("many/%03d.yaml", i)] = "a: 1"
	}
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		many["heavy/"+name+".yaml"] = strings.Repeat("#", applyMaxFile)
	}
	for _, c := range []struct {
		name, folder, want string
		make               func(dir string) error
	}{
		{"above", "../x", "write it without ..", nil},
		{"above inside", "src/../../x", "write it without ..", nil},
		{"no folder", "src/gone", `there is no "src/gone" of the volume "shop-src"`, nil},
		{"nothing to apply", "src", `there is no .yaml or .yml file in "src" of the volume "shop-src"`, nil},
		{"not YAML", "src/readme.md", "src/readme.md is not a YAML file", nil},
		{"a link to a file", "links", "x.yaml: it is a link", func(dir string) error { return os.Symlink("../src/readme.md", filepath.Join(dir, "links/x.yaml")) }},
		{"a link out", "links/x.yaml", "is not followed", func(dir string) error { return os.Symlink(outside, filepath.Join(dir, "links/x.yaml")) }},
		{"a folder that leads out", "links/out", "is not followed", func(dir string) error { return os.Symlink(filepath.Dir(outside), filepath.Join(dir, "links/out")) }},
		{"a pipe", "links", "x.yaml: it is not a file", func(dir string) error { return syscall.Mkfifo(filepath.Join(dir, "links/x.yaml"), 0o644) }},
		{"a large file", "links", "x.yaml: it is larger than 1 MB", func(dir string) error { return os.WriteFile(filepath.Join(dir, "links/x.yaml"), []byte(big), 0o644) }},
		{"many files", "many", `"many" of the volume "shop-src" has 201 YAML files, and a step applies at most 200`, nil},
		{"much together", "heavy", `the YAML files in "heavy" of the volume "shop-src" are larger than 4 MB together`, nil},
	} {
		files := map[string]string{"src/readme.md": "x", "links/readme.md": "x"}
		if c.folder == "many" || c.folder == "heavy" {
			files = many
		}
		n, ctx, in, f := newApply(t, map[string]any{"folder": c.folder}, files)
		if c.make != nil {
			if err := c.make(in.volumes["shop-src"]); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := n.Execute(ctx); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
		if len(f.given) != 0 {
			t.Errorf("%s: applied %v", c.name, f.names())
		}
	}
}

func TestApplyFilesNeedsAVolume(t *testing.T) {
	for _, c := range []struct {
		volume, want string
	}{
		{" ", "set the volume the files are in"},
		{"gone", `the volume "gone" holds nothing yet`},
		{"broken", "disk failed"},
	} {
		n, ctx, _, _ := newApply(t, map[string]any{"volume": c.volume}, nil)
		if _, err := n.Execute(ctx); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v", c.volume, err)
		}
	}
	n, ctx, _, _ := newApply(t, map[string]any{}, nil)
	ctx.files = nil
	if _, err := n.Execute(ctx); err == nil || !strings.Contains(err.Error(), "cannot be applied on this server") {
		t.Errorf("a server that applies no files: %v", err)
	}
	ctx.infra = nil
	if _, err := n.Execute(ctx); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Errorf("a server with no infrastructure: %v", err)
	}
}

// A check changes nothing, and has no files to look at when nothing was
// downloaded before.
func TestApplyFilesCheck(t *testing.T) {
	n, ctx, in, f := newApply(t, map[string]any{}, nil)
	ctx.check = true
	res, err := n.Execute(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if it := res["main"][0]; len(f.given) != 0 || it["changed"] != true || it["name"] != "shop-src/src/deploy" || it["action"] != "apply" {
		t.Errorf("a check with no files: %v, applied %v", it, f.given)
	}

	n, ctx, in, f = newApply(t, map[string]any{}, map[string]string{"src/deploy/shop.yaml": "x"})
	ctx.check = true
	f.done = []nodes.Applied{{File: "shop.yaml", Kind: "container", Name: "shop", Action: "created"}}
	res, err = n.Execute(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if it := res["main"][0]; !f.opts[0].DryRun || it["dryRun"] != true || it["changed"] != true || len(in.settled) != 0 {
		t.Errorf("a check: %+v %v, waited for %v", f.opts, it, in.settled)
	}
	if said := strings.Join(ctx.said, "\n"); !strings.Contains(said, "This is a check") || !strings.Contains(said, "container/shop would be created (shop.yaml)") {
		t.Errorf("it said:\n%s", said)
	}
	ctx.params["folder"] = "../x"
	if _, err := n.Execute(ctx); err == nil {
		t.Error("a check accepts a folder outside the volume")
	}
}

// The step passes on one item for each thing the files describe, and says
// what changed, or that nothing did.
func TestApplyFilesSaysWhatItDid(t *testing.T) {
	n, ctx, in, f := newApply(t, map[string]any{"wait": false}, map[string]string{"src/deploy/shop.yaml": "x"})
	many := make([]resource.Change, maxChangeLines+3)
	for i := range many {
		many[i] = resource.Change{Field: fmt.Sprintf("data.K%d", i), After: "v"}
	}
	f.done = []nodes.Applied{
		{File: "shop.yaml", Kind: "container", Name: "shop", Action: "updated", Changes: []resource.Change{{Field: "copies", Before: 1, After: 2}}},
		{File: "shop.yaml", Kind: "volume", Name: "data", Action: "unchanged"},
		{File: "tell.yaml", Kind: "workflow", Name: "Tell", Action: "created", Version: 1, Notes: []string{"warning: line 3: unknown setting"}},
		{File: "values.yaml", Kind: "config", Name: "values", Action: "updated", Changes: many},
	}
	res, err := n.Execute(ctx)
	if err != nil {
		t.Fatal(err)
	}
	items := res["main"]
	if len(items) != 4 || len(in.settled) != 0 {
		t.Fatalf("%d items, waited for %v", len(items), in.settled)
	}
	if it := items[0]; it["kind"] != "container" || it["name"] != "shop" || it["action"] != "updated" || it["changed"] != true || it["file"] != "shop.yaml" ||
		it["detail"] != "~ copies: 1 -> 2" || it["state"] != nil || it["dryRun"] != nil {
		t.Errorf("the container: %v", it)
	}
	if it := items[1]; it["action"] != "unchanged" || it["changed"] != false || len(it) != 5 {
		t.Errorf("the volume: %v", it)
	}
	if it := items[2]; it["version"] != 1 || it["note"] != "warning: line 3: unknown setting" {
		t.Errorf("the workflow: %v", it)
	}
	if d, _ := items[3]["detail"].(string); strings.Count(d, "\n") != maxChangeLines || !strings.HasSuffix(d, "… and 3 more") {
		t.Errorf("a long change: %q", d)
	}
	said := strings.Join(ctx.said, "\n")
	for _, want := range []string{"container/shop updated (shop.yaml)\n~ copies: 1 -> 2", "workflow/Tell created (tell.yaml)", "tell.yaml: warning: line 3"} {
		if !strings.Contains(said, want) {
			t.Errorf("it did not say %q:\n%s", want, said)
		}
	}
	if strings.Contains(said, "volume/data") || strings.Contains(said, "Nothing to change") {
		t.Errorf("it said:\n%s", said)
	}

	n, ctx, _, _ = newApply(t, map[string]any{}, map[string]string{"src/deploy/shop.yaml": "x"})
	if _, err := n.Execute(ctx); err != nil || !slices.Equal(ctx.said, []string{"Nothing to change: everything is already as the files say (1 in 1)"}) {
		t.Errorf("nothing changed, and it said %q %v", ctx.said, err)
	}

	// Asked only to say what would change, it waits for nothing.
	n, ctx, in, f = newApply(t, map[string]any{"dryRun": true}, map[string]string{"src/deploy/shop.yaml": "x"})
	f.done = []nodes.Applied{{File: "shop.yaml", Kind: "container", Name: "shop", Action: "created"}}
	if _, err := n.Execute(ctx); err != nil || !f.opts[0].DryRun || len(in.settled) != 0 {
		t.Errorf("only saying what would change: %+v, waited for %v %v", f.opts, in.settled, err)
	}
}

// A refused file fails the step; what was applied before it is in the log.
func TestApplyFilesRefused(t *testing.T) {
	n, ctx, _, f := newApply(t, map[string]any{}, map[string]string{"src/deploy/shop.yaml": "x"})
	f.done = []nodes.Applied{{File: "a.yaml", Kind: "volume", Name: "data", Action: "created"}, {File: "a.yaml", Kind: "volume", Name: "old", Action: "unchanged"}}
	f.err = errors.New("shop.yaml, document 2 (container/shop): set the image")
	if _, err := n.Execute(ctx); !errors.Is(err, f.err) {
		t.Errorf("refused: %v", err)
	}
	if !slices.Equal(ctx.said, []string{"volume/data created (a.yaml)"}) {
		t.Errorf("it said %q", ctx.said)
	}
}

func runsImage(name, image string) resource.Object {
	return resource.Object{Kind: "container", Name: name, Spec: map[string]any{"image": image},
		Status: &resource.Status{State: "ready", Summary: "1/1 ready"}}
}

// The step waits for the containers that changed, and says how each is. One
// whose image was never built is not waited for: the next step builds it.
func TestApplyFilesWaits(t *testing.T) {
	built := time.Now().Add(-time.Hour)
	start := func() (nodes.Node, *applyCtx, *fakeInfra) {
		n, ctx, in, f := newApply(t, map[string]any{}, map[string]string{"src/deploy/shop.yaml": "x"})
		f.done = []nodes.Applied{
			{File: "shop.yaml", Kind: "container", Name: "shop", Action: "updated"},
			{File: "shop.yaml", Kind: "container", Name: "site", Action: "unchanged"},
			{File: "shop.yaml", Kind: "container", Name: "new", Action: "created"},
			{File: "shop.yaml", Kind: "domain", Name: "shop.example.com", Action: "created"},
		}
		in.objs = map[string]resource.Object{"container/shop": runsImage("shop", "local/shop:latest"), "container/site": runsImage("site", "nginx:1"),
			"container/new": runsImage("new", "local/new")}
		ctx.images = fakeBuilds{"shop": {Name: "shop", ImageID: "abc", BuiltAt: &built, Context: &domain.BuildContext{Volume: "shop-src"}}, "new": {Name: "new"}}
		return n, ctx, in
	}
	n, ctx, in := start()
	res, err := n.Execute(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(in.settled, []string{"ws|shop"}) {
		t.Errorf("waited for %v", in.settled)
	}
	items := res["main"]
	if items[0]["summary"] != "2/2 ready" || items[1]["summary"] != "1/1 ready" || items[3]["state"] != nil {
		t.Errorf("how they are: %v", items)
	}
	if note, _ := items[2]["note"].(string); items[2]["state"] != nil || !strings.Contains(note, "it starts once its image is built (Build image, new)") {
		t.Errorf("one whose image is not built: %v", items[2])
	}

	// A refused version fails the step, with the file it comes from and,
	// when it ran an image older than the code, what solves it.
	const refused, hint = `shop.yaml: container "shop": version 2 was refused`, "Put the step Build image before this one"
	n, ctx, in = start()
	in.settleErr = errors.New(`container "shop": version 2 was refused: it ended with code 1`)
	if _, err := n.Execute(ctx); err == nil || !strings.HasPrefix(err.Error(), refused) || !strings.Contains(err.Error(), hint) {
		t.Errorf("a version refused with the image of before: %v", err)
	}
	n, ctx, in = start()
	in.settleErr = errors.New(`container "shop": version 2 was refused: it ended with code 1`)
	now := time.Now().Add(time.Minute)
	ctx.images["shop"].BuiltAt = &now
	if _, err := n.Execute(ctx); err == nil || !strings.HasPrefix(err.Error(), refused) || strings.Contains(err.Error(), hint) {
		t.Errorf("a version refused with the image of now: %v", err)
	}
	// An image from elsewhere, and a server that builds none.
	ctx.images = nil
	if _, err := n.Execute(ctx); err == nil || strings.Contains(err.Error(), hint) {
		t.Errorf("a version refused where no image is built: %v", err)
	}
	delete(in.objs, "container/shop")
	if _, err := n.Execute(ctx); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("a container that went away: %v", err)
	}
}

// Several items that ask for the same get it once: the files applied, one
// item for each resource, lead to one build and one restart.
func TestSameThingAskedOnce(t *testing.T) {
	three := []domain.Item{{"kind": "volume", "at": "a"}, {"kind": "build", "at": "a"}, {"kind": "container", "at": "b"}}
	n, ctx, _, f := newApply(t, map[string]any{"folder": "src/{{ $json.at }}"}, map[string]string{"src/a/x.yaml": "x", "src/b/y.yaml": "x"}, three...)
	if _, err := n.Execute(ctx); err != nil || !slices.Equal(f.names(), []string{"x.yaml", "y.yaml"}) {
		t.Errorf("applied %v %v", f.names(), err)
	}

	build := imageBuild()
	builds := fakeBuilds{"shop": {Name: "shop", Status: "ready"}}
	c := &applyCtx{infraCtx: newInfraCtx(build, nil, map[string]any{"image": "shop"}, three...), images: builds}
	res, err := build.Execute(c)
	if err != nil || builds["shop"].Steps != 1 || len(res["main"]) != 1 {
		t.Errorf("built %d times, passed on %v %v", builds["shop"].Steps, res["main"], err)
	}

	action := infraNode(t, "infra.action")
	for _, a := range []struct {
		kind, action string
		times        int
	}{{"container", "restart", 1}, {"container", "stop", 1}, {"container", "rollback", 1}, {"container", "signal", 3}, {"job", "run", 3}} {
		in := &fakeInfra{}
		res, err := action.Execute(newInfraCtx(action, in, map[string]any{"kind": a.kind, "name": "shop", "action": a.action}, three...))
		if err != nil || len(in.acts) != a.times || len(res["main"]) != a.times {
			t.Errorf("%s %s: done %d times, passed on %v %v", a.kind, a.action, len(in.acts), res["main"], err)
		}
	}
	in := &fakeInfra{}
	if _, err := action.Execute(newInfraCtx(action, in, map[string]any{"name": "{{ $json.kind }}", "action": "restart"}, three...)); err != nil || len(in.acts) != 3 {
		t.Errorf("three containers: %v %v", in.acts, err)
	}
}
