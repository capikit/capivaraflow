package workload

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/runconfig"
	"capivaraflow/internal/store"
)

// Secrets and configs are kept in the generic table.

// Limits of what secrets and configs hold.
const (
	maxSourceKeys  = 100
	maxSourceBytes = 1 << 20
)

type secretKind struct{ m *Desk }
type configKind struct{ m *Desk }

// users lists the containers and jobs whose definition uses
// something ("container/web"), found by test.
func (m *Desk) users(ctx context.Context, ws string, test func(network string, vols []domain.ServiceVolume, refs []string) bool) ([]string, error) {
	var out []string
	if m.orch != nil {
		svcs, err := m.orch.List(ctx, ws, "")
		if err != nil {
			return nil, err
		}
		for _, s := range svcs {
			if by := ref(s); test(s.Network, withHelperVolumes(s.Volumes, s.Helpers), readBy(s)) && !desk.Dropped(ctx, by) {
				out = append(out, by)
			}
		}
	}
	jobs, err := m.store.Jobs(ctx, ws)
	if err != nil {
		return nil, err
	}
	for _, j := range jobs {
		if test(j.Network, withHelperVolumes(j.Volumes, j.Helpers), j.Secrets()) && !desk.Dropped(ctx, "job/"+j.Name) {
			out = append(out, "job/"+j.Name)
		}
	}
	sort.Strings(out)
	return out, nil
}

// withHelperVolumes is every volume a container mounts, its helpers' too.
func withHelperVolumes(vols []domain.ServiceVolume, hs []domain.Helper) []domain.ServiceVolume {
	if len(hs) == 0 {
		return vols
	}
	out := append([]domain.ServiceVolume(nil), vols...)
	for _, h := range hs {
		out = append(out, h.Volumes...)
	}
	return out
}

// MountingVolumes maps volume folders to who mounts them.
func (m *Desk) MountingVolumes(ctx context.Context, ws string) (map[string][]string, error) {
	out := map[string][]string{}
	add := func(who string, vols []domain.ServiceVolume) {
		for _, v := range vols {
			if l := out[v.Source]; !filepath.IsAbs(v.Source) && (len(l) == 0 || l[len(l)-1] != who) {
				out[v.Source] = append(l, who)
			}
		}
	}
	if m.orch != nil {
		svcs, _ := m.orch.List(ctx, ws, "")
		for _, s := range svcs {
			add(ref(s), withHelperVolumes(s.Volumes, s.Helpers))
		}
	}
	jobs, err := m.store.Jobs(ctx, ws)
	for _, j := range jobs {
		add("job/"+j.Name, withHelperVolumes(j.Volumes, j.Helpers))
	}
	return out, err
}

// UsingNetwork lists the containers and jobs on a network.
func (m *Desk) UsingNetwork(ctx context.Context, ws, name string) ([]string, error) {
	return m.users(ctx, ws, func(n string, _ []domain.ServiceVolume, _ []string) bool { return n == name })
}

// ImagesInUse is every image an application or job of a workspace (of any,
// when ws is empty) names or runs: a version runs the one it began with, by
// its id, whatever has that name by now. It also returns the workspaces that
// have some.
func (m *Desk) ImagesInUse(ctx context.Context, ws string) (images, workspaces []string, err error) {
	svcs, err := m.store.Services(ctx, ws, "")
	if err != nil {
		return nil, nil, err
	}
	for _, s := range svcs {
		images, workspaces = append(images, s.Image), append(workspaces, s.WorkspaceID)
		for _, h := range s.Helpers {
			images = append(images, h.Image)
		}
		current, _, err := m.versionImages(ctx, s)
		if err != nil {
			return nil, nil, err
		}
		if current != "" {
			images = append(images, current)
		}
	}
	jobs, err := m.store.Jobs(ctx, ws)
	if err != nil {
		return nil, nil, err
	}
	for _, j := range jobs {
		images, workspaces = append(images, j.Image), append(workspaces, j.WorkspaceID)
		for _, h := range j.Helpers {
			images = append(images, h.Image)
		}
	}
	return images, workspaces, nil
}

// ImagesToGoBackTo is, for every application, the image of the version an
// update that fails goes back to.
func (m *Desk) ImagesToGoBackTo(ctx context.Context) ([]string, error) {
	svcs, err := m.store.Services(ctx, "", "")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, s := range svcs {
		_, before, err := m.versionImages(ctx, s)
		if err != nil {
			return nil, err
		}
		if before != "" {
			out = append(out, before)
		}
	}
	return out, nil
}

// versionImages are the images of an application's current version and of the
// last one that worked before it, by their ids.
func (m *Desk) versionImages(ctx context.Context, s domain.Service) (current, before string, err error) {
	revs, err := m.store.ServiceRevisions(ctx, s.ID)
	for _, r := range revs { // newest first
		switch {
		case r.Number == s.Revision:
			current = r.ImageID
		case r.Number < s.Revision && r.State == domain.RolloutComplete:
			return current, r.ImageID, err
		}
	}
	return current, "", err
}

// Secrets and configs.

// sourceData checks a secret's or config's values.
func sourceData(data map[string]string) error {
	if len(data) > maxSourceKeys {
		return domain.Invalid("data", fmt.Sprintf("at most %d keys", maxSourceKeys))
	}
	size := 0
	for k, v := range data {
		if k == "" || strings.ContainsAny(k, "=/ \t\n\x00") || len(k) > 253 {
			return domain.Invalid("data", fmt.Sprintf("%q: a key uses letters, digits, '-', '_' and '.'", k))
		}
		size += len(k) + len(v)
	}
	if size > maxSourceBytes {
		return domain.Invalid("data", "at most 1 MB in all")
	}
	return nil
}

// secretData reads a secret's values.
func (m *Desk) secretData(ctx context.Context, r store.InfraResource) (map[string]string, error) {
	data := map[string]string{}
	if len(r.Data) == 0 {
		return data, nil
	}
	if m.vault == nil {
		return nil, errors.New("secrets are unavailable on this server")
	}
	if err := m.vault.DecryptJSON(ctx, r.WorkspaceID, r.Data, &data); err != nil {
		return nil, fmt.Errorf("secret %q cannot be read: %w", r.Name, err)
	}
	return data, nil
}

// Source reads a secret or config for the containers that use it
// (runconfig.Sources).
func (m *Desk) Source(ctx context.Context, ws, kind, name string) (runconfig.Source, error) {
	if kind != "secret" && kind != "config" {
		return runconfig.Source{}, fmt.Errorf("%w: a %s holds no values to read", domain.ErrNotFound, kind)
	}
	r, err := m.records.Row(ctx, ws, kind, name)
	if o, ok := desk.Planned(ctx, kind, name); ok && errors.Is(err, domain.ErrNotFound) {
		// The dry run would have made it: its keys are known, and no
		// value is needed, since nothing starts.
		data := map[string]string{}
		if given, _ := o.Spec["data"].(map[string]any); given != nil {
			for k := range given {
				data[k] = ""
			}
		}
		if gen, _ := o.Spec["generate"].([]any); gen != nil {
			for _, k := range gen {
				data[fmt.Sprint(k)] = ""
			}
		}
		return runconfig.Source{Data: data}, nil
	}
	if err != nil {
		return runconfig.Source{}, err
	}
	switch kind {
	case "secret":
		data, err := m.secretData(ctx, r)
		return runconfig.Source{Data: data, Version: r.Version}, err
	case "config":
		var spec resource.ConfigSpec
		_ = json.Unmarshal(r.Spec, &spec)
		return runconfig.Source{Data: spec.Data, Version: r.Version}, nil
	}
	return runconfig.Source{}, fmt.Errorf("%w: %s %q", domain.ErrNotFound, kind, name)
}

func keysOf(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// sourceUsers lists who reads a secret or config.
func (m *Desk) sourceUsers(ctx context.Context, ws, kind, name string) ([]string, error) {
	want := kind + "/" + name
	return m.users(ctx, ws, func(_ string, _ []domain.ServiceVolume, refs []string) bool {
		for _, r := range refs {
			if r == want {
				return true
			}
		}
		return false
	})
}

func (k secretKind) List(ctx context.Context, ws string) ([]resource.Object, error) {
	rows, err := k.m.records.Rows(ctx, ws, "secret")
	if err != nil {
		return nil, err
	}
	out := make([]resource.Object, 0, len(rows))
	for _, r := range rows {
		out = append(out, k.object(ctx, r))
	}
	return out, nil
}

func (k secretKind) object(ctx context.Context, r store.InfraResource) resource.Object {
	o := k.m.records.Object(ctx, r)
	var keys []string
	_ = json.Unmarshal(r.Spec, &struct {
		Keys *[]string `json:"keys"`
	}{&keys})
	o.Spec = map[string]any{}
	if gen := storedGenerate(r); len(gen) > 0 {
		o.Spec["generate"] = gen
	}
	o.Meta.Version = r.Version
	users, _ := k.m.sourceUsers(ctx, r.WorkspaceID, "secret", r.Name)
	if users == nil {
		users = []string{}
	}
	if keys == nil {
		keys = []string{}
	}
	o.Status = &resource.Status{State: resource.StateIdle, Summary: keyCount(len(keys)),
		Details: map[string]any{"keys": keys, "usedBy": users, "version": r.Version}}
	if len(users) > 0 {
		o.Status.State = resource.StateReady
	}
	return o
}

func (k secretKind) Get(ctx context.Context, ws, name string) (resource.Object, error) {
	r, err := k.m.records.Row(ctx, ws, "secret", name)
	if err != nil {
		return resource.Object{}, err
	}
	return k.object(ctx, r), nil
}

// comparable is a secret's spec with fingerprints instead of values, so a
// change is seen and reported without a value.
func (k secretKind) Comparable(ctx context.Context, ws string, obj resource.Object) (map[string]any, error) {
	data, err := k.fullData(ctx, ws, obj)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for key, v := range data {
		sum := sha256.Sum256([]byte(v))
		out[key] = hex.EncodeToString(sum[:6])
	}
	cmp := map[string]any{"data": out}
	if gen, err := k.generate(obj); err != nil {
		return nil, err
	} else if len(gen) > 0 {
		cmp["generate"] = gen
	}
	return cmp, nil
}

// storedGenerate is the list of generated keys a secret's row holds.
func storedGenerate(r store.InfraResource) []any {
	var spec struct {
		Generate []any `json:"generate"`
	}
	_ = json.Unmarshal(r.Spec, &spec)
	return spec.Generate
}

// generate is the secret's list of generated keys as obj has it. An edit
// or an applied file reaches here merged with what is stored, so a list
// that is not there has been cleared.
func (k secretKind) generate(obj resource.Object) ([]any, error) {
	raw := obj.Spec["generate"]
	if raw == nil {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, domain.Invalid("generate", "write the generated keys as a list: [password]")
	}
	for _, v := range list {
		if s, ok := v.(string); !ok || s == "" {
			return nil, domain.Invalid("generate", "a generated key is a name: [password]")
		}
	}
	return list, nil
}

// randomSecret is a value nobody chose: 32 letters and digits.
func randomSecret() (string, error) {
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b), nil
}

// fullData is the secret's values after obj: the stored ones, with obj's
// data merged in (a key set to null is removed).
func (k secretKind) fullData(ctx context.Context, ws string, obj resource.Object) (map[string]string, error) {
	data := map[string]string{}
	if r, err := k.m.records.Row(ctx, ws, "secret", obj.Name); err == nil {
		if data, err = k.m.secretData(ctx, r); err != nil {
			return nil, err
		}
	}
	if raw, ok := obj.Spec["data"]; ok {
		change, ok := raw.(map[string]any)
		if !ok && raw != nil {
			return nil, domain.Invalid("data", "write the data as KEY: value pairs")
		}
		if raw == nil {
			data = map[string]string{}
		}
		for key, v := range change {
			if v == nil {
				delete(data, key)
				continue
			}
			data[key] = fmt.Sprint(v)
		}
	}
	gen, err := k.generate(obj)
	if err != nil {
		return nil, err
	}
	for _, key := range gen {
		if _, has := data[key.(string)]; !has {
			if data[key.(string)], err = randomSecret(); err != nil {
				return nil, err
			}
		}
	}
	return data, nil
}

func (k secretKind) Save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt desk.Opts) error {
	data, err := k.fullData(ctx, ws, obj)
	if err != nil {
		return err
	}
	if err := sourceData(data); err != nil {
		return err
	}
	if opt.DryRun {
		_, err := k.m.records.ProjectRef(ctx, ws, obj.Project)
		return err
	}
	if k.m.vault == nil {
		return errors.New("secrets are unavailable on this server")
	}
	sealed, err := k.m.vault.EncryptJSON(ctx, ws, data)
	if err != nil {
		return err
	}
	spec := map[string]any{"keys": keysOf(data)}
	if gen, _ := k.generate(obj); len(gen) > 0 {
		spec["generate"] = gen
	}
	if _, err := k.m.records.Save(ctx, ws, obj, spec, sealed, "", opt); err != nil {
		return err
	}
	k.m.kickOrch()
	return nil
}

func (k secretKind) Remove(ctx context.Context, ws string, obj resource.Object, opt desk.Opts) error {
	by, err := k.m.sourceUsers(ctx, ws, "secret", obj.Name)
	if err != nil {
		return err
	}
	if len(by) > 0 {
		return desk.InUse("secret", obj.Name, by)
	}
	if opt.DryRun {
		return nil
	}
	return k.m.records.Delete(ctx, ws, "secret", obj.Name)
}

func (k configKind) List(ctx context.Context, ws string) ([]resource.Object, error) {
	rows, err := k.m.records.Rows(ctx, ws, "config")
	if err != nil {
		return nil, err
	}
	out := make([]resource.Object, 0, len(rows))
	for _, r := range rows {
		out = append(out, k.object(ctx, r))
	}
	return out, nil
}

func (k configKind) object(ctx context.Context, r store.InfraResource) resource.Object {
	o := k.m.records.Object(ctx, r)
	o.Meta.Version = r.Version
	var spec resource.ConfigSpec
	_ = json.Unmarshal(r.Spec, &spec)
	users, _ := k.m.sourceUsers(ctx, r.WorkspaceID, "config", r.Name)
	if users == nil {
		users = []string{}
	}
	o.Status = &resource.Status{State: resource.StateIdle, Summary: keyCount(len(spec.Data)),
		Details: map[string]any{"usedBy": users, "version": r.Version}}
	if len(users) > 0 {
		o.Status.State = resource.StateReady
	}
	return o
}

func (k configKind) Get(ctx context.Context, ws, name string) (resource.Object, error) {
	r, err := k.m.records.Row(ctx, ws, "config", name)
	if err != nil {
		return resource.Object{}, err
	}
	return k.object(ctx, r), nil
}

func (k configKind) Save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt desk.Opts) error {
	var spec resource.ConfigSpec
	if err := resource.DecodeSpec(obj, &spec); err != nil {
		return err
	}
	if err := sourceData(spec.Data); err != nil {
		return err
	}
	if opt.DryRun {
		_, err := k.m.records.ProjectRef(ctx, ws, obj.Project)
		return err
	}
	if _, err := k.m.records.Save(ctx, ws, obj, spec, nil, "", opt); err != nil {
		return err
	}
	k.m.kickOrch()
	return nil
}

func (k configKind) Remove(ctx context.Context, ws string, obj resource.Object, opt desk.Opts) error {
	by, err := k.m.sourceUsers(ctx, ws, "config", obj.Name)
	if err != nil {
		return err
	}
	if len(by) > 0 {
		return desk.InUse("config", obj.Name, by)
	}
	if opt.DryRun {
		return nil
	}
	return k.m.records.Delete(ctx, ws, "config", obj.Name)
}

// kickOrch makes the orchestrator look again (a secret or config changed:
// the copies that read it are replaced).
func (m *Desk) kickOrch() {
	if m.orch != nil {
		m.orch.Kick()
	}
}

// keyCount is the summary of a secret or config: "1 key", "3 keys".
func keyCount(n int) string {
	if n == 1 {
		return "1 key"
	}
	return fmt.Sprintf("%d keys", n)
}
