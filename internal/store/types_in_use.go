package store

import (
	"context"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

// TypesInUse counts the workflows (as drawn, and as published) that hold each
// step type and the connections of each connection type.
func (s *Store) TypesInUse(ctx context.Context) (map[string]int, error) {
	used := map[string]int{}
	var wfs []workflowRow
	if err := s.rd.NewSelect().Model(&wfs).Column("id", "graph", "published_version_id").Scan(ctx); err != nil {
		return nil, err
	}
	graphs := map[string][]domain.Graph{}
	var published []string
	for _, w := range wfs {
		graphs[w.ID] = append(graphs[w.ID], w.Graph)
		if w.PublishedVersionID != nil && *w.PublishedVersionID != "" {
			published = append(published, *w.PublishedVersionID)
		}
	}
	for len(published) > 0 { // in parts: a query takes only so many values
		part := published[:min(len(published), 500)]
		published = published[len(part):]
		var vs []versionRow
		if err := s.rd.NewSelect().Model(&vs).Column("workflow_id", "graph").Where("id IN (?)", bun.In(part)).Scan(ctx); err != nil {
			return nil, err
		}
		for _, v := range vs {
			graphs[v.WorkflowID] = append(graphs[v.WorkflowID], v.Graph)
		}
	}
	for _, gs := range graphs {
		seen := map[string]bool{}
		for _, g := range gs {
			for _, n := range g.Nodes {
				if !seen[n.Type] {
					seen[n.Type] = true
					used[n.Type]++
				}
			}
		}
	}
	var creds []credentialRow
	if err := s.rd.NewSelect().Model(&creds).Column("type").Scan(ctx); err != nil {
		return nil, err
	}
	for _, c := range creds {
		used[c.Type]++
	}
	return used, nil
}
