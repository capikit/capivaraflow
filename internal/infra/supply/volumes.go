package supply

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"unicode/utf8"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/store"
)

type volumeKind struct{ d *Desk }

// VolumeNames maps the workspace's volume folders to their names.
func (d *Desk) VolumeNames(ctx context.Context, ws string) map[string]string {
	out := map[string]string{}
	list, err := d.records.Rows(ctx, ws, "volume")
	if err != nil {
		return out
	}
	for _, v := range list {
		out[v.Ref] = v.Name
	}
	return out
}

// VolumeSizes maps the workspace's volumes to the most each may hold, in MB
// (0: no limit).
func (d *Desk) VolumeSizes(ctx context.Context, ws string) map[string]int64 {
	out := map[string]int64{}
	list, err := d.records.Rows(ctx, ws, "volume")
	if err != nil {
		return out
	}
	for _, v := range list {
		var spec resource.VolumeSpec
		_ = json.Unmarshal(v.Spec, &spec)
		out[v.Name] = spec.SizeMB
	}
	return out
}

// VolumeRef is the engine's name for a volume; domain.ErrNotFound when the
// workspace has none of that name.
func (d *Desk) VolumeRef(ctx context.Context, ws, name string) (string, error) {
	r, err := d.records.Row(ctx, ws, "volume", name)
	return r.Ref, err
}

// Volumes.

func (k volumeKind) List(ctx context.Context, ws string) ([]resource.Object, error) {
	rows, err := k.d.records.Rows(ctx, ws, "volume")
	if err != nil {
		return nil, err
	}
	sizes := map[string]container.VolumeInfo{}
	if vs, ok := k.d.engine.(container.VolumeStore); ok {
		if list, err := vs.Volumes(ctx); err == nil {
			for _, v := range list {
				sizes[v.Name] = v
			}
		}
	}
	used, _ := k.d.users.MountingVolumes(ctx, ws)
	out := make([]resource.Object, 0, len(rows))
	for _, r := range rows {
		out = append(out, k.object(ctx, r, sizes, used))
	}
	return out, nil
}

func (k volumeKind) object(ctx context.Context, r store.InfraResource, sizes map[string]container.VolumeInfo, used map[string][]string) resource.Object {
	o := k.d.records.Object(ctx, r)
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
		details["sizeMb"] = math.Round(v.SizeMB*100) / 100
		if o.Status.Summary = sizeText(v.SizeMB); spec.SizeMB > 0 && o.Status.Summary == "empty" {
			o.Status.Summary = "0 MB"
		}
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

// sizeText is a size for people: small files are not 0.0 MB.
func sizeText(mb float64) string {
	switch b := math.Round(mb * (1 << 20)); {
	case b <= 0:
		return "empty"
	case b < 1<<10:
		return fmt.Sprintf("%.0f B", b)
	case b < 1<<20:
		return fmt.Sprintf("%.1f KB", b/(1<<10))
	case mb < 1<<10:
		return fmt.Sprintf("%.1f MB", mb)
	}
	return fmt.Sprintf("%.1f GB", mb/(1<<10))
}

func (k volumeKind) Get(ctx context.Context, ws, name string) (resource.Object, error) {
	r, err := k.d.records.Row(ctx, ws, "volume", name)
	if err != nil {
		return resource.Object{}, err
	}
	sizes := map[string]container.VolumeInfo{}
	if vs, ok := k.d.engine.(container.VolumeStore); ok {
		if list, err := vs.Volumes(ctx); err == nil {
			for _, v := range list {
				sizes[v.Name] = v
			}
		}
	}
	used, _ := k.d.users.MountingVolumes(ctx, ws)
	return k.object(ctx, r, sizes, used), nil
}

func (k volumeKind) Save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt desk.Opts) error {
	var spec resource.VolumeSpec
	if err := resource.DecodeSpec(obj, &spec); err != nil {
		return err
	}
	if spec.SizeMB < 0 {
		return domain.Invalid("sizeMb", "0 (no limit) or more")
	}
	ref, err := k.d.store.VolumeRef(ctx, ws, obj.Name)
	if err != nil {
		return err
	}
	if cur != nil {
		ref = ""
	} else if _, err := k.d.records.ByRef(ctx, "volume", ref); err == nil {
		return fmt.Errorf("%w: volume %q exists", domain.ErrConflict, obj.Name)
	}
	if opt.DryRun {
		_, err = k.d.records.ProjectRef(ctx, ws, obj.Project)
		return err
	}
	_, err = k.d.records.Save(ctx, ws, obj, spec, nil, ref, opt)
	return err
}

func (k volumeKind) Remove(ctx context.Context, ws string, obj resource.Object, opt desk.Opts) error {
	r, err := k.d.records.Row(ctx, ws, "volume", obj.Name)
	if err != nil {
		return err
	}
	used, err := k.d.users.MountingVolumes(ctx, ws)
	if err != nil {
		return err
	}
	if by := used[r.Ref]; len(by) > 0 {
		return desk.InUse("volume", obj.Name, by)
	}
	if opt.DryRun {
		return nil
	}
	if vs, ok := k.d.engine.(container.VolumeStore); ok {
		err := vs.RemoveVolume(ctx, r.Ref)
		if errors.Is(err, container.ErrVolumeInUse) {
			return fmt.Errorf("%w: %s", domain.ErrConflict, err.Error())
		}
		if err != nil && !errors.Is(err, container.ErrNotFound) {
			return err
		}
	}
	_ = k.d.store.ForgetVolume(ctx, ws, r.Ref)
	return k.d.records.Delete(ctx, ws, "volume", obj.Name)
}

func (k volumeKind) Act(ctx context.Context, ws string, obj *resource.Object, action string, args map[string]any, opt desk.Opts) (any, error) {
	p := desk.ArgString(args, "path")
	switch action {
	case "files":
		return k.d.ListVolumeFiles(ctx, ws, obj.Name, p)
	case "read":
		f, info, err := k.d.OpenVolumeFile(ctx, ws, obj.Name, p)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		enc := desk.ArgString(args, "encoding")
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
		content := []byte(desk.ArgString(args, "content"))
		switch desk.ArgString(args, "encoding") {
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
		n, err := k.d.WriteVolumeFile(ctx, ws, obj.Name, p, bytes.NewReader(content))
		if err != nil {
			return nil, err
		}
		return map[string]any{"path": p, "size": n}, nil
	case "remove":
		if opt.DryRun {
			return map[string]any{"message": "would remove " + p}, nil
		}
		if err := k.d.RemoveVolumePath(ctx, ws, obj.Name, p, desk.ArgBool(args, "recursive")); err != nil {
			return nil, err
		}
		return map[string]any{"message": "removed " + p}, nil
	}
	return nil, domain.Invalid("action", "unknown action "+action)
}
