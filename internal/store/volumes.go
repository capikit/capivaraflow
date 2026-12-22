package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

// volumeRow records which workspace a named volume belongs to, so one
// workspace cannot mount another's files and unused volumes stay listed.
type volumeRow struct {
	bun.BaseModel `bun:"table:volumes"`
	Name          string    `bun:",pk,type:varchar(128)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	ProjectID     string    `bun:",nullzero,type:varchar(64)"` // empty: no project
	CreatedAt     time.Time `bun:",notnull"`
}

// claimVolumes records the named volumes (not host paths) as the
// workspace's, and refuses names another workspace owns. A volume seen for
// the first time goes into projectID, the project of what mounts it.
func claimVolumes(ctx context.Context, db bun.IDB, workspaceID, projectID string, vols []domain.ServiceVolume) error {
	for _, v := range vols {
		if v.Source == "" || strings.HasPrefix(v.Source, "/") {
			continue
		}
		var cur volumeRow
		err := db.NewSelect().Model(&cur).Where("name = ?", v.Source).Scan(ctx)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			if _, err := db.NewInsert().Model(&volumeRow{Name: v.Source, WorkspaceID: workspaceID, ProjectID: projectID, CreatedAt: now()}).Exec(ctx); err != nil {
				return err
			}
		case err != nil:
			return err
		case cur.WorkspaceID != workspaceID:
			return domain.Invalid("volumes", fmt.Sprintf("the volume name %q is taken; pick another", v.Source))
		}
	}
	return nil
}

// ClaimVolumes records volume names as the workspace's, for containers a
// workflow step starts; it refuses a name another workspace owns.
func (s *Store) ClaimVolumes(ctx context.Context, workspaceID string, names []string) error {
	vols := make([]domain.ServiceVolume, 0, len(names))
	for _, n := range names {
		vols = append(vols, domain.ServiceVolume{Source: n})
	}
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		return claimVolumes(ctx, tx, workspaceID, "", vols)
	})
}

// Volumes lists the names of a workspace's volumes.
func (s *Store) Volumes(ctx context.Context, workspaceID string) ([]string, error) {
	var names []string
	err := s.rd.NewSelect().Model((*volumeRow)(nil)).Column("name").Where("workspace_id = ?", workspaceID).Order("name ASC").Scan(ctx, &names)
	return names, err
}

// VolumeEntry is a named volume of a workspace and the project it is in.
type VolumeEntry struct {
	Name      string `json:"name"`
	ProjectID string `json:"projectId"`
}

// VolumeEntries lists a workspace's volumes with their project.
func (s *Store) VolumeEntries(ctx context.Context, workspaceID string) ([]VolumeEntry, error) {
	var rows []volumeRow
	if err := s.rd.NewSelect().Model(&rows).Where("workspace_id = ?", workspaceID).Order("name ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]VolumeEntry, len(rows))
	for i, r := range rows {
		out[i] = VolumeEntry{Name: r.Name, ProjectID: r.ProjectID}
	}
	return out, nil
}

// ForgetVolume drops a workspace's claim on a volume.
func (s *Store) ForgetVolume(ctx context.Context, workspaceID, name string) error {
	return deleteOne(ctx, s.db.NewDelete().Model((*volumeRow)(nil)).Where("workspace_id = ? AND name = ?", workspaceID, name))
}

// VolumeRef is the engine's name for a new volume resource of the
// workspace. A volume a workflow step already used before volumes became
// resources keeps its folder (it was named by the plain name), so its
// files stay; any other gets a name of its own workspace.
func (s *Store) VolumeRef(ctx context.Context, workspaceID, name string) (string, error) {
	n, err := s.rd.NewSelect().Model((*volumeRow)(nil)).Where("name = ? AND workspace_id = ?", name, workspaceID).Count(ctx)
	if err != nil {
		return "", err
	}
	if n > 0 {
		return name, nil
	}
	return domain.VolumeDisk(workspaceID, name), nil
}
