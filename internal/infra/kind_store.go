package infra

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/runconfig"
	"capivaraflow/internal/store"
)

// Volumes, secrets, configs and networks are kept in the generic table.

// Vault seals a secret's values.
type Vault interface {
	EncryptJSON(ctx context.Context, ws string, val any) ([]byte, error)
	DecryptJSON(ctx context.Context, ws string, data []byte, out any) error
}

// Limits of what secrets and configs hold.
const (
	maxSourceKeys  = 100
	maxSourceBytes = 1 << 20
)

type volumeKind struct{ m *Manager }
type secretKind struct{ m *Manager }
type configKind struct{ m *Manager }
type networkKind struct{ m *Manager }

// rowObject turns a row of the generic table into its object.
func (m *Manager) rowObject(ctx context.Context, r store.InfraResource) resource.Object {
	o := resource.Object{Kind: r.Kind, Name: r.Name, Project: m.ProjectName(ctx, r.WorkspaceID, r.ProjectID), Spec: map[string]any{},
		Meta: &resource.Meta{CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, CreatedBy: r.CreatedBy}}
	_ = json.Unmarshal(r.Spec, &o.Spec)
	applyRow(&o, r)
	return o
}

func (m *Manager) rows(ctx context.Context, ws, kind string) ([]store.InfraResource, error) {
	return m.Store.InfraResources(ctx, ws, kind)
}

func (m *Manager) row(ctx context.Context, ws, kind, name string) (store.InfraResource, error) {
	return m.Store.InfraResource(ctx, ws, kind, name)
}

// saveRow stores the generic part of an object.
func (m *Manager) saveRow(ctx context.Context, ws string, obj resource.Object, spec any, data []byte, ref string, opt Opts) (store.InfraResource, error) {
	pid, err := m.ProjectRef(ctx, ws, obj.Project)
	if err != nil {
		return store.InfraResource{}, err
	}
	cur, getErr := m.row(ctx, ws, obj.Kind, obj.Name)
	exists := getErr == nil
	if pid, err = m.placeNew(ctx, ws, pid, exists); err != nil {
		return store.InfraResource{}, err
	}
	b, err := json.Marshal(spec)
	if err != nil {
		return store.InfraResource{}, err
	}
	r := store.InfraResource{WorkspaceID: ws, ProjectID: pid, Kind: obj.Kind, Name: obj.Name, Spec: b, Data: data, Ref: ref,
		Labels: obj.Labels, CreatedBy: opt.UserID}
	if exists {
		r.Owner, r.ManagedWorkflow, r.ManagedNode = cur.Owner, cur.ManagedWorkflow, cur.ManagedNode
		if data == nil {
			r.Data = cur.Data
		}
	}
	out, _, err := m.Store.SaveInfraResource(ctx, r)
	return out, err
}

// users lists the pods, deployments and jobs whose definition uses
// something ("pod/web"), found by test.
func (m *Manager) users(ctx context.Context, ws string, test func(network string, vols []domain.ServiceVolume, refs []string) bool) ([]string, error) {
	var out []string
	if m.Orch != nil {
		svcs, err := m.Orch.List(ctx, ws, "")
		if err != nil {
			return nil, err
		}
		for _, s := range svcs {
			if ref := workloadKind(s) + "/" + s.Name; test(s.Network, withHelperVolumes(s.Volumes, s.Helpers), s.Secrets()) && !dropped(ctx, ref) {
				out = append(out, ref)
			}
		}
	}
	jobs, err := m.Store.Jobs(ctx, ws)
	if err != nil {
		return nil, err
	}
	for _, j := range jobs {
		if test(j.Network, withHelperVolumes(j.Volumes, j.Helpers), j.Secrets()) && !dropped(ctx, "job/"+j.Name) {
			out = append(out, "job/"+j.Name)
		}
	}
	sort.Strings(out)
	return out, nil
}

// withHelperVolumes is every volume a pod mounts, its helpers' too.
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

func inUse(kind, name string, by []string) error {
	return fmt.Errorf("%w: %s %q is used by %s; remove it from them first", domain.ErrConflict, kind, name, strings.Join(by, ", "))
}

// Volumes.

// volumeDisk is the folder a new volume of the workspace gets.
func volumeDisk(ws, name string) string { return domain.VolumeDisk(ws, name) }

func (k volumeKind) list(ctx context.Context, ws string) ([]resource.Object, error) {
	rows, err := k.m.rows(ctx, ws, "volume")
	if err != nil {
		return nil, err
	}
	sizes := map[string]container.VolumeInfo{}
	if vs, ok := k.m.Engine.(container.VolumeStore); ok {
		if list, err := vs.Volumes(ctx); err == nil {
			for _, v := range list {
				sizes[v.Name] = v
			}
		}
	}
	used, _ := k.m.volumeUsers(ctx, ws)
	out := make([]resource.Object, 0, len(rows))
	for _, r := range rows {
		out = append(out, k.object(ctx, r, sizes, used))
	}
	return out, nil
}

func (k volumeKind) object(ctx context.Context, r store.InfraResource, sizes map[string]container.VolumeInfo, used map[string][]string) resource.Object {
	o := k.m.rowObject(ctx, r)
	var spec resource.VolumeSpec
	_ = json.Unmarshal(r.Spec, &spec)
	details := map[string]any{"usedBy": used[r.Ref]}
	if used[r.Ref] == nil {
		details["usedBy"] = []string{}
	}
	o.Status = &resource.Status{State: resource.StateIdle, Summary: "empty", Details: details}
	if len(used[r.Ref]) > 0 {
		o.Status.State = resource.StateReady
	}
	if v, ok := sizes[r.Ref]; ok && v.SizeMB >= 0 {
		details["sizeMb"] = v.SizeMB
		o.Status.Summary = fmt.Sprintf("%.1f MB", v.SizeMB)
		if spec.SizeMB > 0 {
			o.Status.Summary += fmt.Sprintf(" of %d MB", spec.SizeMB)
			if v.SizeMB > float64(spec.SizeMB) {
				o.Status.State, o.Status.Reason = resource.StateFailed, "Full"
				o.Status.Message = fmt.Sprintf("it holds %.1f MB, more than its %d MB", v.SizeMB, spec.SizeMB)
			}
		}
	}
	return o
}

// volumeUsers maps volume folders to who mounts them.
func (m *Manager) volumeUsers(ctx context.Context, ws string) (map[string][]string, error) {
	out := map[string][]string{}
	add := func(who string, vols []domain.ServiceVolume) {
		for _, v := range vols {
			if l := out[v.Source]; !filepath.IsAbs(v.Source) && (len(l) == 0 || l[len(l)-1] != who) {
				out[v.Source] = append(l, who)
			}
		}
	}
	if m.Orch != nil {
		svcs, _ := m.Orch.List(ctx, ws, "")
		for _, s := range svcs {
			add(workloadKind(s)+"/"+s.Name, withHelperVolumes(s.Volumes, s.Helpers))
		}
	}
	jobs, err := m.Store.Jobs(ctx, ws)
	for _, j := range jobs {
		add("job/"+j.Name, withHelperVolumes(j.Volumes, j.Helpers))
	}
	return out, err
}

func (k volumeKind) get(ctx context.Context, ws, name string) (resource.Object, error) {
	r, err := k.m.row(ctx, ws, "volume", name)
	if err != nil {
		return resource.Object{}, err
	}
	sizes := map[string]container.VolumeInfo{}
	if vs, ok := k.m.Engine.(container.VolumeStore); ok {
		if list, err := vs.Volumes(ctx); err == nil {
			for _, v := range list {
				sizes[v.Name] = v
			}
		}
	}
	used, _ := k.m.volumeUsers(ctx, ws)
	return k.object(ctx, r, sizes, used), nil
}

func (k volumeKind) save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt Opts) error {
	var spec resource.VolumeSpec
	if err := resource.DecodeSpec(obj, &spec); err != nil {
		return err
	}
	if spec.SizeMB < 0 {
		return domain.Invalid("sizeMb", "0 (no limit) or more")
	}
	ref, err := k.m.Store.VolumeRef(ctx, ws, obj.Name)
	if err != nil {
		return err
	}
	if cur != nil {
		ref = ""
	} else if _, err := k.m.Store.InfraResourceByRef(ctx, "volume", ref); err == nil {
		return fmt.Errorf("%w: volume %q exists", domain.ErrConflict, obj.Name)
	}
	if opt.DryRun {
		_, err = k.m.ProjectRef(ctx, ws, obj.Project)
		return err
	}
	_, err = k.m.saveRow(ctx, ws, obj, spec, nil, ref, opt)
	return err
}

func (k volumeKind) remove(ctx context.Context, ws string, obj resource.Object, opt Opts) error {
	r, err := k.m.row(ctx, ws, "volume", obj.Name)
	if err != nil {
		return err
	}
	used, err := k.m.volumeUsers(ctx, ws)
	if err != nil {
		return err
	}
	if by := used[r.Ref]; len(by) > 0 {
		return inUse("volume", obj.Name, by)
	}
	if opt.DryRun {
		return nil
	}
	if vs, ok := k.m.Engine.(container.VolumeStore); ok {
		err := vs.RemoveVolume(ctx, r.Ref)
		if errors.Is(err, container.ErrVolumeInUse) {
			return fmt.Errorf("%w: %s", domain.ErrConflict, err.Error())
		}
		if err != nil && !errors.Is(err, container.ErrNotFound) {
			return err
		}
	}
	_ = k.m.Store.ForgetVolume(ctx, ws, r.Ref)
	return k.m.Store.DeleteInfraResource(ctx, ws, "volume", obj.Name)
}

func (k volumeKind) act(ctx context.Context, ws string, obj *resource.Object, action string, args map[string]any, opt Opts) (any, error) {
	p := argString(args, "path")
	switch action {
	case "files":
		return k.m.ListVolumeFiles(ctx, ws, obj.Name, p)
	case "read":
		f, info, err := k.m.OpenVolumeFile(ctx, ws, obj.Name, p)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		enc := argString(args, "encoding")
		if enc != "" && enc != "text" && enc != "base64" {
			return nil, domain.Invalid("encoding", "encoding is text or base64")
		}
		const max = 256 << 10
		buf := make([]byte, max)
		n, err := io.ReadFull(f, buf)
		if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
			return nil, err
		}
		data := buf[:n]
		out := map[string]any{"path": p, "size": info.Size(), "truncated": info.Size() > int64(n)}
		// A file that is not text comes as base64 (asked, or found).
		if enc == "base64" || (enc == "" && !utf8.Valid(data)) {
			out["content"], out["encoding"] = base64.StdEncoding.EncodeToString(data), "base64"
		} else {
			out["content"], out["encoding"] = string(data), "text"
		}
		return out, nil
	case "write":
		if opt.DryRun {
			return map[string]any{"message": "would write " + p}, nil
		}
		content := []byte(argString(args, "content"))
		switch argString(args, "encoding") {
		case "", "text":
		case "base64":
			raw, err := base64.StdEncoding.DecodeString(string(content))
			if err != nil {
				return nil, domain.Invalid("content", "content is not base64: "+err.Error())
			}
			content = raw
		default:
			return nil, domain.Invalid("encoding", "encoding is text or base64")
		}
		n, err := k.m.WriteVolumeFile(ctx, ws, obj.Name, p, bytes.NewReader(content))
		if err != nil {
			return nil, err
		}
		return map[string]any{"path": p, "size": n}, nil
	case "remove":
		if opt.DryRun {
			return map[string]any{"message": "would remove " + p}, nil
		}
		if err := k.m.RemoveVolumePath(ctx, ws, obj.Name, p, argBool(args, "recursive")); err != nil {
			return nil, err
		}
		return map[string]any{"message": "removed " + p}, nil
	}
	return nil, domain.Invalid("action", "unknown action "+action)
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
func (m *Manager) secretData(ctx context.Context, r store.InfraResource) (map[string]string, error) {
	data := map[string]string{}
	if len(r.Data) == 0 {
		return data, nil
	}
	if m.Vault == nil {
		return nil, errors.New("secrets are unavailable on this server")
	}
	if err := m.Vault.DecryptJSON(ctx, r.WorkspaceID, r.Data, &data); err != nil {
		return nil, fmt.Errorf("secret %q cannot be read: %w", r.Name, err)
	}
	return data, nil
}

// Source reads a secret or config for the pods that use it
// (runconfig.Sources).
func (m *Manager) Source(ctx context.Context, ws, kind, name string) (runconfig.Source, error) {
	r, err := m.row(ctx, ws, kind, name)
	if o, ok := planned(ctx, kind, name); ok && errors.Is(err, domain.ErrNotFound) && (kind == "secret" || kind == "config") {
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
func (m *Manager) sourceUsers(ctx context.Context, ws, kind, name string) ([]string, error) {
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

func (k secretKind) list(ctx context.Context, ws string) ([]resource.Object, error) {
	rows, err := k.m.rows(ctx, ws, "secret")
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
	o := k.m.rowObject(ctx, r)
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

func (k secretKind) get(ctx context.Context, ws, name string) (resource.Object, error) {
	r, err := k.m.row(ctx, ws, "secret", name)
	if err != nil {
		return resource.Object{}, err
	}
	return k.object(ctx, r), nil
}

// comparable is a secret's spec with fingerprints instead of values, so a
// change is seen and reported without a value.
func (k secretKind) comparable(ctx context.Context, ws string, obj resource.Object) (map[string]any, error) {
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
	if r, err := k.m.row(ctx, ws, "secret", obj.Name); err == nil {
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

func (k secretKind) save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt Opts) error {
	data, err := k.fullData(ctx, ws, obj)
	if err != nil {
		return err
	}
	if err := sourceData(data); err != nil {
		return err
	}
	if opt.DryRun {
		_, err := k.m.ProjectRef(ctx, ws, obj.Project)
		return err
	}
	if k.m.Vault == nil {
		return errors.New("secrets are unavailable on this server")
	}
	sealed, err := k.m.Vault.EncryptJSON(ctx, ws, data)
	if err != nil {
		return err
	}
	spec := map[string]any{"keys": keysOf(data)}
	if gen, _ := k.generate(obj); len(gen) > 0 {
		spec["generate"] = gen
	}
	if _, err := k.m.saveRow(ctx, ws, obj, spec, sealed, "", opt); err != nil {
		return err
	}
	k.m.kickOrch()
	return nil
}

func (k secretKind) remove(ctx context.Context, ws string, obj resource.Object, opt Opts) error {
	by, err := k.m.sourceUsers(ctx, ws, "secret", obj.Name)
	if err != nil {
		return err
	}
	if len(by) > 0 {
		return inUse("secret", obj.Name, by)
	}
	if opt.DryRun {
		return nil
	}
	return k.m.Store.DeleteInfraResource(ctx, ws, "secret", obj.Name)
}

func (k configKind) list(ctx context.Context, ws string) ([]resource.Object, error) {
	rows, err := k.m.rows(ctx, ws, "config")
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
	o := k.m.rowObject(ctx, r)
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

func (k configKind) get(ctx context.Context, ws, name string) (resource.Object, error) {
	r, err := k.m.row(ctx, ws, "config", name)
	if err != nil {
		return resource.Object{}, err
	}
	return k.object(ctx, r), nil
}

func (k configKind) save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt Opts) error {
	var spec resource.ConfigSpec
	if err := resource.DecodeSpec(obj, &spec); err != nil {
		return err
	}
	if err := sourceData(spec.Data); err != nil {
		return err
	}
	if opt.DryRun {
		_, err := k.m.ProjectRef(ctx, ws, obj.Project)
		return err
	}
	if _, err := k.m.saveRow(ctx, ws, obj, spec, nil, "", opt); err != nil {
		return err
	}
	k.m.kickOrch()
	return nil
}

func (k configKind) remove(ctx context.Context, ws string, obj resource.Object, opt Opts) error {
	by, err := k.m.sourceUsers(ctx, ws, "config", obj.Name)
	if err != nil {
		return err
	}
	if len(by) > 0 {
		return inUse("config", obj.Name, by)
	}
	if opt.DryRun {
		return nil
	}
	return k.m.Store.DeleteInfraResource(ctx, ws, "config", obj.Name)
}

// kickOrch makes the orchestrator look again (a secret or config changed:
// the pods that read it are replaced).
func (m *Manager) kickOrch() {
	if m.Orch != nil {
		m.Orch.Kick()
	}
}

// Networks: default always exists; others are made by hand.

func (k networkKind) object(ctx context.Context, ws string, r store.InfraResource) resource.Object {
	o := k.m.rowObject(ctx, r)
	name := r.Name
	users, _ := k.m.users(ctx, ws, func(n string, _ []domain.ServiceVolume, _ []string) bool { return n == name })
	if users == nil {
		users = []string{}
	}
	engineName := container.NetworkFor(name, ws)
	details := map[string]any{"usedBy": users}
	o.Status = &resource.Status{State: resource.StateIdle, Summary: fmt.Sprintf("%d using it", len(users))}
	if sn, ok := k.m.Engine.(interface{ NetworkSubnet(string) string }); ok {
		if subnet := sn.NetworkSubnet(engineName); subnet != "" {
			details["subnet"] = subnet
			o.Status.Summary = subnet + ", " + o.Status.Summary
		}
	}
	if len(users) > 0 {
		o.Status.State = resource.StateReady
	}
	o.Status.Details = details
	return o
}

func (k networkKind) defaultNetwork(ctx context.Context, ws string) resource.Object {
	return k.object(ctx, ws, store.InfraResource{WorkspaceID: ws, Kind: "network", Name: domain.NetworkDefault, Spec: json.RawMessage("{}")})
}

func (k networkKind) list(ctx context.Context, ws string) ([]resource.Object, error) {
	rows, err := k.m.rows(ctx, ws, "network")
	if err != nil {
		return nil, err
	}
	out := []resource.Object{k.defaultNetwork(ctx, ws)}
	for _, r := range rows {
		out = append(out, k.object(ctx, ws, r))
	}
	return out, nil
}

func (k networkKind) get(ctx context.Context, ws, name string) (resource.Object, error) {
	if name == domain.NetworkDefault {
		return k.defaultNetwork(ctx, ws), nil
	}
	r, err := k.m.row(ctx, ws, "network", name)
	if err != nil {
		return resource.Object{}, err
	}
	return k.object(ctx, ws, r), nil
}

func (k networkKind) save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt Opts) error {
	switch obj.Name {
	case domain.NetworkDefault, domain.NetworkNone, domain.NetworkHost, "private", "isolated":
		return domain.Invalid("name", obj.Name+" is a name the networks setting already uses; pick another")
	}
	if _, err := domain.NormalizeNetwork(obj.Name); err != nil {
		return domain.Invalid("name", "a network's name is up to 32 lowercase letters, digits and dashes")
	}
	if opt.DryRun {
		_, err := k.m.ProjectRef(ctx, ws, obj.Project)
		return err
	}
	_, err := k.m.saveRow(ctx, ws, obj, resource.NetworkSpec{}, nil, container.NetworkFor(obj.Name, ws), opt)
	return err
}

func (k networkKind) remove(ctx context.Context, ws string, obj resource.Object, opt Opts) error {
	if obj.Name == domain.NetworkDefault {
		return domain.Invalid("name", "the default network always exists")
	}
	name := obj.Name
	by, err := k.m.users(ctx, ws, func(n string, _ []domain.ServiceVolume, _ []string) bool { return n == name })
	if err != nil {
		return err
	}
	if len(by) > 0 {
		return inUse("network", name, by)
	}
	if opt.DryRun {
		return nil
	}
	return k.m.Store.DeleteInfraResource(ctx, ws, "network", name)
}

// keyCount is the summary of a secret or config: "1 key", "3 keys".
func keyCount(n int) string {
	if n == 1 {
		return "1 key"
	}
	return fmt.Sprintf("%d keys", n)
}
