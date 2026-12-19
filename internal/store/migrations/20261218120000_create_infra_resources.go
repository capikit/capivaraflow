package migrations

import (
	"context"
	"fmt"
	"time"

	"github.com/uptrace/bun"
)

// Infrastructure resources that have no table of their own (volumes,
// secrets, configs, networks), and the labels and owner of every resource.
// Volumes are named per workspace from here on: the names already in the
// volumes table are copied, each keeping its folder on disk (ref).
// The tables below are a copy of what this migration created: they never
// change. A later change to these tables is a migration of its own.
func init() {
	up, down := createTables(
		table{model: (*infraResources)(nil), indexes: []index{
			{name: "idx_infra_resources_name", unique: true, columns: []string{"workspace_id", "kind", "name"}},
		}},
	)
	Migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		if err := up(ctx, db); err != nil {
			return err
		}
		var old []volumes
		if err := db.NewSelect().Model(&old).Scan(ctx); err != nil {
			return fmt.Errorf("read volumes: %w", err)
		}
		for i, v := range old {
			t := v.CreatedAt
			r := infraResources{ID: fmt.Sprintf("vol%013d%06d", t.UnixMilli(), i), WorkspaceID: v.WorkspaceID, ProjectID: v.ProjectID,
				Kind: "volume", Name: v.Name, Spec: "{}", Ref: v.Name, Labels: "{}", Version: 1, CreatedAt: t, UpdatedAt: t}
			if _, err := db.NewInsert().Model(&r).Exec(ctx); err != nil {
				return fmt.Errorf("copy volume %s: %w", v.Name, err)
			}
		}
		return nil
	}, down)
}

type infraResources struct {
	bun.BaseModel `bun:"table:infra_resources"`
	ID            string `bun:",pk,type:varchar(64)"`
	WorkspaceID   string `bun:",notnull,type:varchar(64)"`
	ProjectID     string `bun:",notnull,type:varchar(64),default:''"`
	Kind          string `bun:",notnull,type:varchar(32)"`
	Name          string `bun:",notnull,type:varchar(128)"`
	// Spec is the resource's fields (JSON); Data its sealed values (a
	// secret's); Ref what it is called elsewhere (a volume's folder).
	Spec    string `bun:",notnull,type:text"`
	Data    []byte `bun:",nullzero"`
	Ref     string `bun:",notnull,type:varchar(255),default:''"`
	Labels  string `bun:",notnull,type:text"`
	Version int    `bun:",notnull,default:1"`
	// Owner: the resource it goes away with (kind/name); ManagedWorkflow
	// and ManagedNode: the workflow node that declares it.
	Owner           string    `bun:",notnull,type:varchar(200),default:''"`
	ManagedWorkflow string    `bun:",notnull,type:varchar(64),default:''"`
	ManagedNode     string    `bun:",notnull,type:varchar(128),default:''"`
	CreatedBy       string    `bun:",notnull,type:varchar(64),default:''"`
	CreatedAt       time.Time `bun:",notnull"`
	UpdatedAt       time.Time `bun:",notnull"`
}
