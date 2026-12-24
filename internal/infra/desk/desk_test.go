package desk

import (
	"context"
	"strings"
	"testing"

	"capivaraflow/internal/infra/resource"
)

// A part reads and changes only the records of its own kinds.
func TestRecordsKeepToTheirKinds(t *testing.T) {
	r, ctx := NewRecords(nil, "firewall"), context.Background()
	calls := map[string]func() error{
		"rows":       func() error { _, err := r.Rows(ctx, "ws", "secret"); return err },
		"everywhere": func() error { _, err := r.Everywhere(ctx, "secret"); return err },
		"row":        func() error { _, err := r.Row(ctx, "ws", "secret", "db"); return err },
		"delete":     func() error { return r.Delete(ctx, "ws", "secret", "db") },
		"save": func() error {
			_, err := r.Save(ctx, "ws", resource.Object{Kind: "secret", Name: "db"}, nil, nil, "", Opts{})
			return err
		},
	}
	for name, call := range calls {
		if err := call(); err == nil || !strings.Contains(err.Error(), "secret belong to another part") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
