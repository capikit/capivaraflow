package store

import (
	"context"

	"github.com/uptrace/bun"
)

// credentialRefRow says that an application or a job reads a connection.
type credentialRefRow struct {
	bun.BaseModel `bun:"table:credential_refs"`
	OwnerID       string `bun:",pk,type:varchar(64)"`
	Credential    string `bun:",pk,type:varchar(200)"` // the connection's name
	WorkspaceID   string `bun:",notnull,type:varchar(64)"`
	OwnerKind     string `bun:",notnull,type:varchar(16)"` // application | job
	OwnerName     string `bun:",notnull,type:varchar(64)"`
}

// CredentialUse is an application or a job that reads a connection.
type CredentialUse struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// setCredentialRefs records the connections an application or job reads,
// replacing what it read before.
func setCredentialRefs(ctx context.Context, db bun.IDB, ws, kind, ownerID, ownerName string, names []string) error {
	if err := clearCredentialRefs(ctx, db, ownerID); err != nil {
		return err
	}
	if len(names) == 0 {
		return nil
	}
	rows := make([]credentialRefRow, len(names))
	for i, n := range names {
		rows[i] = credentialRefRow{OwnerID: ownerID, Credential: n, WorkspaceID: ws, OwnerKind: kind, OwnerName: ownerName}
	}
	_, err := db.NewInsert().Model(&rows).Exec(ctx)
	return err
}

func clearCredentialRefs(ctx context.Context, db bun.IDB, ownerID string) error {
	_, err := db.NewDelete().Model((*credentialRefRow)(nil)).Where("owner_id = ?", ownerID).Exec(ctx)
	return err
}

// CredentialUses lists the applications and jobs that read a connection.
func (s *Store) CredentialUses(ctx context.Context, workspaceID, name string) ([]CredentialUse, error) {
	var rows []credentialRefRow
	if err := s.rd.NewSelect().Model(&rows).Where("workspace_id = ? AND credential = ?", workspaceID, name).
		Order("owner_kind ASC", "owner_name ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]CredentialUse, len(rows))
	for i, r := range rows {
		out[i] = CredentialUse{Kind: r.OwnerKind, Name: r.OwnerName}
	}
	return out, nil
}
