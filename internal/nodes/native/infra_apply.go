package native

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/nodes"
)

// Limits of the files one step applies. Together they fit in one request to
// the API (10 MB), which is how they are applied.
const (
	applyMaxFiles = 200
	applyMaxFile  = 1 << 20
	applyMaxBytes = 4 << 20
)

// infraApply is the step that makes the workspace as the YAML files of a
// folder say. After git.fetch, a push to a repository changes not only a
// program's image but what the program is: its port, its variables, its
// address. It acts as a person (nodes.Files), because whoever may push
// decides what the files say.
func infraApply() nodes.Node {
	return define(nodes.Descriptor{
		Type: nodes.ApplyFiles, DisplayName: "Apply files", Category: "infra", Layer: "infra", Icon: "folder-sync", Risk: nodes.RiskWrite, Check: true,
		Description: "Makes the workspace as the YAML files of a folder say: creates or changes the containers, domains, jobs, tables, workflows and apps they describe. What is already as its file says is left alone, and a file that goes away deletes nothing.",
		Params: []nodes.ParamSpec{
			{Name: "volume", Label: "Volume", Type: nodes.TString, Required: true, Placeholder: "shop-src", NoExpr: true,
				Description: "Where the files are: the one the step Get the code writes to."},
			{Name: "folder", Label: "Folder or file", Type: nodes.TString, Default: "src/deploy",
				Description: "In the volume. Of a folder, the .yaml and .yml files directly in it."},
			{Name: "secrets", Label: "Secrets the files may use", Type: nodes.TString, Placeholder: "shop-db, shop-mail", NoExpr: true,
				Description: "Whoever changes the repository decides what the files say, so a file that gives a program a secret not named here is refused. It counts when an owner or admin publishes the workflow."},
			{Name: "wait", Label: "Wait until it works", Type: nodes.TBoolean, Default: true,
				Description: "The step ends when every container that changed is ready, and fails with the reason when a new version is refused."},
			{Name: "dryRun", Advanced: true, Label: "Only say what would change", Type: nodes.TBoolean, Default: false,
				Description: "Nothing is created or changed."},
		},
		AgentHints: `After git.fetch, with the same volume: folder is where git.fetch wrote (src) plus the folder of the repository, or one file. ` +
			`The files are those of capi apply (kind: container, domain, volume, build…, table:, workflow:, app:), several documents in one separated by ---. They are all checked first, then applied in the right order; workflows are published. ` +
			`It acts as the person who published the workflow, with what that person may do now (a test: as who runs it), never more. A program gets a secret it did not read before only when "secrets" names it and that person is an owner or admin. ` +
			`Refused: a resource a workflow manages, and a workflow that has a step like this one, the running one too (keep its file out of the folder). ` +
			`Output: one item for each thing the files describe: {"kind","name","action":"created|updated|unchanged","changed","file","detail","note","version"}, and for a container {state,reason,message,summary}. ` +
			`image.build and infra.action restart after it still run once; to do anything else once, put it before or join the items first. ` +
			`Push to deploy: trigger.git -> git.fetch -> infra.apply -> image.build (local/shop) -> infra.action restart. When the image's build is in the files too and a push may change it, or the program and its definition together, apply the build's file first and the folder after image.build.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		in, err := c.Infra()
		if err != nil {
			return nil, err
		}
		files, err := c.Files()
		if err != nil {
			return nil, err
		}
		volume, _ := c.Raw("volume").(string)
		if volume = strings.ToLower(strings.TrimSpace(volume)); volume == "" {
			return nil, errors.New("set the volume the files are in")
		}
		secrets, _ := c.Raw("secrets").(string)
		names := strings.FieldsFunc(strings.ToLower(secrets), func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
		seen := asked{}
		out, err := perItem(c, 1, func(i int, _ domain.Item) ([]domain.Item, error) {
			folder, err := c.String("folder", i)
			if err != nil {
				return nil, err
			}
			folder = cmp.Or(strings.Trim(strings.TrimSpace(folder), "/"), ".")
			if !seen.first(i, folder) {
				return nil, nil
			}
			dry, err := c.Bool("dryRun", i)
			if err != nil {
				return nil, err
			}
			dry = dry || c.Check()
			set, err := filesIn(c, in, volume, folder)
			if c.Check() {
				// A check gets no code: what is in the volume is of the run before.
				c.Log("This is a check: it looks at the files the volume has now, not at those a run would get")
				if errors.Is(err, errNoFiles) {
					c.Log("%v", err)
					return []domain.Item{{"name": volume + "/" + folder, "action": "apply", "changed": true}}, nil
				}
			}
			if err != nil {
				return nil, err
			}
			done, err := files.Apply(c.Ctx(), set.files, nodes.FilesOpts{DryRun: dry, Secrets: names})
			items := appliedItems(c, done, dry)
			if err != nil {
				return nil, err // what was applied before it stays, and is in the log
			}
			if !slices.ContainsFunc(done, nodes.Applied.Changed) {
				c.Log("Nothing to change: everything is already as the files say (%d in %d)", len(done), len(set.files))
			}
			if wait, _ := c.Bool("wait", i); wait && !dry {
				err = settleApplied(c, in, items, volume, set.newest)
			}
			return items, err
		})
		return nodes.Main(out), err
	})
}

// asked are the things the items before asked for: several items (one for
// each resource of the files that were applied, say) that ask for the same
// build or restart get it once.
type asked map[string]int

// first reports whether item i is the first to ask for it.
func (a asked) first(i int, what ...any) bool {
	key := fmt.Sprintf("%q", what)
	if by, ok := a[key]; ok && by != i {
		return false
	}
	a[key] = i
	return true
}

// appliedItems is what the step passes on; it says in the log what changed.
func appliedItems(c nodes.Context, done []nodes.Applied, dry bool) []domain.Item {
	items := make([]domain.Item, 0, len(done))
	for _, a := range done {
		item := domain.Item{"kind": a.Kind, "name": a.Name, "action": a.Action, "changed": a.Changed(), "file": a.File}
		detail, note := changesOf(a.Changes), strings.Join(a.Notes, "\n")
		for key, v := range map[string]any{"dryRun": dry, "version": a.Version, "detail": detail, "note": note} {
			if nodes.Truthy(v) {
				item[key] = v
			}
		}
		if a.Changed() {
			verb := a.Action
			if dry {
				verb = "would be " + verb
			}
			c.Log("%s", strings.TrimSpace(fmt.Sprintf("%s/%s %s (%s)\n%s", a.Kind, a.Name, verb, a.File, detail)))
		}
		if note != "" {
			c.Log("%s: %s", a.File, note)
		}
		items = append(items, item)
	}
	return items
}

// maxChangeLines is how many changed fields of one resource are told.
const maxChangeLines = 20

func changesOf(changes []resource.Change) string {
	text := resource.FormatChanges(changes[:min(len(changes), maxChangeLines)])
	if more := len(changes) - maxChangeLines; more > 0 {
		text += fmt.Sprintf("… and %d more", more)
	}
	return strings.TrimSpace(text)
}

// settleApplied waits until the containers that changed work, and adds to
// the items how each container is. Every one that does not work is told.
func settleApplied(c nodes.Context, in nodes.Infra, items []domain.Item, volume string, code time.Time) error {
	var bad []error
	for _, item := range items {
		if item["kind"] != "container" {
			continue
		}
		name, _ := item["name"].(string)
		o, err := in.Get(c.Ctx(), c.WorkspaceID(), "container", name)
		if err != nil {
			return err
		}
		def := builtHere(c, o)
		switch {
		case item["changed"] != true:
		case def != nil && def.ImageID == "":
			note := fmt.Sprintf("not waited for: it starts once its image is built (Build image, %s)", def.Name)
			item["note"] = note
			c.Log("container/%s: %s", name, note)
			continue
		default:
			if o, err = in.Settle(c.Ctx(), c.WorkspaceID(), name); err == nil {
				break
			}
			if def != nil && def.Context != nil && def.Context.Volume == volume && def.BuiltAt != nil && def.BuiltAt.Before(code) {
				err = fmt.Errorf("%w\nIt ran the image %s as it was before this code. Put the step Build image before this one, and a push can change the program and its file together", err, def.Name)
			}
			bad = append(bad, fmt.Errorf("%v: %w", item["file"], err))
		}
		stateOf(item, o)
	}
	return errors.Join(bad...)
}

// builtHere is the build that makes a container's image, nil when the image
// comes from elsewhere.
func builtHere(c nodes.Context, o resource.Object) *domain.ImageBuild {
	var cs resource.ContainerSpec
	if resource.DecodeSpec(o, &cs) != nil {
		return nil
	}
	name, local := strings.CutPrefix(cs.Image, domain.ImagePrefix)
	if !local {
		return nil
	}
	images, err := c.Images()
	if err != nil {
		return nil
	}
	name, _, _ = strings.Cut(name, ":")
	def, err := images.Image(c.Ctx(), c.WorkspaceID(), name)
	if err != nil {
		return nil
	}
	return &def
}

// errNoFiles means that there is nothing to apply where the step looks.
var errNoFiles = errors.New("no files")

// noFiles is errNoFiles in words.
type noFiles string

func (e noFiles) Error() string        { return string(e) }
func (e noFiles) Is(target error) bool { return target == errNoFiles }

// fileSet is the files the step applies.
type fileSet struct {
	files  []nodes.File
	newest time.Time // when the last one was written
}

// filesIn reads the YAML files directly in a folder of a volume, or one
// file. Nothing outside that folder is read: not by "..", nor by a link.
func filesIn(c nodes.Context, in nodes.Infra, volume, at string) (fileSet, error) {
	var set fileSet
	if slices.Contains(strings.Split(at, "/"), "..") {
		return set, errors.New("the folder is in the volume: write it without ..")
	}
	at = path.Clean(at)
	where := fmt.Sprintf("the volume %q", volume)
	if at != "." {
		where = fmt.Sprintf("%q of %s", at, where)
	}
	vol, err := in.VolumeRoot(c.Ctx(), c.WorkspaceID(), volume)
	if errors.Is(err, domain.ErrNotFound) {
		return set, noFiles(fmt.Sprintf("the volume %q holds nothing yet: a step before this one puts the files there (Get the code)", volume))
	}
	if err != nil {
		return set, err
	}
	defer vol.Close()
	info, err := vol.Stat(at)
	if errors.Is(err, fs.ErrNotExist) {
		return set, noFiles("there is no " + where)
	}
	if err != nil {
		return set, fmt.Errorf("%s cannot be read (a link that leads out of the volume is not followed): %w", where, err)
	}
	dir, names := at, []string(nil)
	if !info.IsDir() {
		if dir, names = path.Dir(at), []string{path.Base(at)}; !isYAML(at) {
			return set, fmt.Errorf("%s is not a YAML file (.yaml or .yml)", at)
		}
	}
	folder, err := vol.OpenRoot(dir)
	if err != nil {
		return set, err
	}
	defer folder.Close()
	if names == nil {
		if names, err = yamlNames(folder); err != nil {
			return set, err
		}
	}
	if len(names) > applyMaxFiles {
		return set, fmt.Errorf("%s has %d YAML files, and a step applies at most %d", where, len(names), applyMaxFiles)
	}
	size := 0
	for _, name := range names {
		data, written, err := readYAML(folder, name)
		if err != nil {
			return set, fmt.Errorf("%s: %w", name, err)
		}
		if size += len(data); size > applyMaxBytes {
			return set, fmt.Errorf("the YAML files in %s are larger than %d MB together", where, applyMaxBytes>>20)
		}
		set.files = append(set.files, nodes.File{Name: name, Data: data})
		if written.After(set.newest) {
			set.newest = written
		}
	}
	if len(set.files) == 0 {
		return set, noFiles("there is no .yaml or .yml file in " + where)
	}
	return set, nil
}

func isYAML(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	return ext == ".yaml" || ext == ".yml"
}

// yamlNames are the YAML files of a folder, by name; hidden ones and
// folders are left out.
func yamlNames(folder *os.Root) ([]string, error) {
	f, err := folder.Open(".")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	all, err := f.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range all {
		if !e.IsDir() && isYAML(e.Name()) && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	return names, nil
}

// readYAML reads one file, and says when it was written.
func readYAML(folder *os.Root, name string) (data []byte, written time.Time, err error) {
	// Look before opening: a link is not followed, and opening a pipe waits
	// for someone to write to it (O_NONBLOCK covers a change in between).
	info, err := folder.Lstat(name)
	switch {
	case err != nil:
		return nil, written, err
	case info.Mode()&fs.ModeSymlink != 0:
		return nil, written, errors.New("it is a link, and links are not followed: put the file itself in the folder")
	case !info.Mode().IsRegular():
		return nil, written, errors.New("it is not a file")
	}
	f, err := folder.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, written, err
	}
	defer f.Close()
	if data, err = io.ReadAll(io.LimitReader(f, applyMaxFile+1)); err != nil {
		return nil, written, err
	}
	if len(data) > applyMaxFile {
		return nil, written, fmt.Errorf("it is larger than %d MB", applyMaxFile>>20)
	}
	return data, info.ModTime(), nil
}
