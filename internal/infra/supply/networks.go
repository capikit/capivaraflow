package supply

import (
	"context"
	"encoding/json"
	"fmt"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/store"
)

type networkKind struct{ d *Desk }

// HasNetwork: domain.ErrNotFound when the workspace has no network of that
// name (the default always exists and is not asked for).
func (d *Desk) HasNetwork(ctx context.Context, ws, name string) error {
	_, err := d.records.Row(ctx, ws, "network", name)
	return err
}

// Networks: default always exists; others are made by hand.

func (k networkKind) object(ctx context.Context, ws string, r store.InfraResource) resource.Object {
	o := k.d.records.Object(ctx, r)
	name := r.Name
	users, _ := k.d.users.UsingNetwork(ctx, ws, name)
	if users == nil {
		users = []string{}
	}
	engineName := container.NetworkFor(name, ws)
	details := map[string]any{"usedBy": users}
	o.Status = &resource.Status{State: resource.StateIdle, Summary: fmt.Sprintf("%d using it", len(users))}
	if sn, ok := k.d.engine.(interface{ NetworkSubnet(string) string }); ok {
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

func (k networkKind) List(ctx context.Context, ws string) ([]resource.Object, error) {
	rows, err := k.d.records.Rows(ctx, ws, "network")
	if err != nil {
		return nil, err
	}
	out := []resource.Object{k.defaultNetwork(ctx, ws)}
	for _, r := range rows {
		out = append(out, k.object(ctx, ws, r))
	}
	return out, nil
}

func (k networkKind) Get(ctx context.Context, ws, name string) (resource.Object, error) {
	if name == domain.NetworkDefault {
		return k.defaultNetwork(ctx, ws), nil
	}
	r, err := k.d.records.Row(ctx, ws, "network", name)
	if err != nil {
		return resource.Object{}, err
	}
	return k.object(ctx, ws, r), nil
}

func (k networkKind) Save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt desk.Opts) error {
	switch obj.Name {
	case domain.NetworkDefault, domain.NetworkNone, domain.NetworkHost, "private", "isolated":
		return domain.Invalid("name", obj.Name+" is a name the networks setting already uses; pick another")
	}
	if _, err := domain.NormalizeNetwork(obj.Name); err != nil {
		return domain.Invalid("name", "a network's name is up to 32 lowercase letters, digits and dashes")
	}
	if opt.DryRun {
		_, err := k.d.records.ProjectRef(ctx, ws, obj.Project)
		return err
	}
	_, err := k.d.records.Save(ctx, ws, obj, resource.NetworkSpec{}, nil, container.NetworkFor(obj.Name, ws), opt)
	return err
}

func (k networkKind) Remove(ctx context.Context, ws string, obj resource.Object, opt desk.Opts) error {
	if obj.Name == domain.NetworkDefault {
		return domain.Invalid("name", "the default network always exists")
	}
	name := obj.Name
	by, err := k.d.users.UsingNetwork(ctx, ws, name)
	if err != nil {
		return err
	}
	if len(by) > 0 {
		return desk.InUse("network", name, by)
	}
	if opt.DryRun {
		return nil
	}
	return k.d.records.Delete(ctx, ws, "network", name)
}
