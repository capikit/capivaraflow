package store

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/uptrace/bun"
)

// Applications gained startup, readiness and liveness checks. Their one
// older check (health: {path, port}) was a readiness check: rewrite it in
// the new form, so every stored application reads the same way. The stop
// and log settings of applications and jobs are new optional fields of the
// same JSON specs and need no change.
func init() {
	migrations.MustRegister(upgradeHealthChecks, func(ctx context.Context, db *bun.DB) error {
		return nil // older versions ignore the new form; nothing to undo
	})
}

type specRow struct {
	ID   string `bun:",pk"`
	Spec []byte
}

func upgradeHealthChecks(ctx context.Context, db *bun.DB) error {
	var rows []specRow
	if err := db.NewSelect().Table("services").Column("id", "spec").Scan(ctx, &rows); err != nil {
		return fmt.Errorf("read services: %w", err)
	}
	for _, r := range rows {
		b, ok := legacyHealthToReadiness(r.Spec)
		if !ok {
			continue
		}
		if _, err := db.NewUpdate().Table("services").Set("spec = ?", string(b)).Where("id = ?", r.ID).Exec(ctx); err != nil {
			return fmt.Errorf("update service %s: %w", r.ID, err)
		}
	}
	return nil
}

// legacyHealthToReadiness moves health.path and health.port into
// health.readiness (an HTTP check with a path, else a TCP one). ok is false
// when the spec has nothing to change.
func legacyHealthToReadiness(spec []byte) ([]byte, bool) {
	var s map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(spec))
	dec.UseNumber()
	if len(spec) == 0 || dec.Decode(&s) != nil || len(s["health"]) == 0 {
		return nil, false
	}
	var h map[string]any
	d2 := json.NewDecoder(bytes.NewReader(s["health"]))
	d2.UseNumber()
	if d2.Decode(&h) != nil || h == nil {
		return nil, false
	}
	path, hasPath := h["path"].(string)
	port, hasPort := h["port"]
	if (!hasPath || path == "") && !hasPort {
		return nil, false
	}
	if _, set := h["readiness"]; !set {
		probe := map[string]any{"type": "tcp"}
		if path != "" {
			probe = map[string]any{"type": "http", "path": path}
		}
		if hasPort {
			probe["port"] = port
		}
		h["readiness"] = probe
	}
	delete(h, "path")
	delete(h, "port")
	hb, err := json.Marshal(h)
	if err != nil {
		return nil, false
	}
	s["health"] = hb
	out, err := json.Marshal(s)
	if err != nil {
		return nil, false
	}
	return out, true
}
