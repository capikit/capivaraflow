package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/uptrace/bun"

	"llmflow/internal/domain"
)

// The canvas now flows left to right. Existing workflows and their versions
// were laid out top to bottom; transpose them so they read the same way.
func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		for _, table := range []string{"workflows", "workflow_versions"} {
			if err := transposeGraphs(ctx, db, table); err != nil {
				return err
			}
		}
		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		return nil // positions stay as they are; a later layout change re-arranges them
	})
}

type graphRow struct {
	ID    string `bun:",pk"`
	Graph []byte
}

func transposeGraphs(ctx context.Context, db *bun.DB, table string) error {
	var rows []graphRow
	if err := db.NewSelect().Table(table).Column("id", "graph").Scan(ctx, &rows); err != nil {
		return fmt.Errorf("read %s: %w", table, err)
	}
	for _, r := range rows {
		var g domain.Graph
		if len(r.Graph) == 0 || json.Unmarshal(r.Graph, &g) != nil || len(g.Nodes) == 0 {
			continue
		}
		domain.TransposeLayout(&g)
		b, err := json.Marshal(g)
		if err != nil {
			return err
		}
		if _, err := db.NewUpdate().Table(table).Set("graph = ?", string(b)).Where("id = ?", r.ID).Exec(ctx); err != nil {
			return fmt.Errorf("update %s %s: %w", table, r.ID, err)
		}
	}
	return nil
}
