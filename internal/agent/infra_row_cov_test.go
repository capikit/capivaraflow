package agent

import (
	"context"
	"strings"
	"testing"

	"capivaraflow/internal/infra/resource"
)

func TestInfraRowReleasedCov(t *testing.T) {
	row := InfraRow(resource.Object{Kind: "volume", Name: "data", Meta: &resource.Meta{ReleasedFrom: "Shop"}})
	if row["noOwner"] != "let go by the workflow Shop" {
		t.Fatalf("row: %v", row)
	}
}

// A path is not fetched: the assistant is pointed at the check of a domain.
func TestFetchURLPathCov(t *testing.T) {
	r := &run{ctx: context.Background()}
	if _, err := r.fetchURL(map[string]any{"url": "/api/v1/health"}); err == nil || !strings.Contains(err.Error(), "infra_action") {
		t.Fatalf("path: %v", err)
	}
	if _, err := r.fetchURL(map[string]any{"url": "ftp://203.0.113.5/x"}); err == nil || !strings.Contains(err.Error(), "only http") {
		t.Fatalf("ftp: %v", err)
	}
}
