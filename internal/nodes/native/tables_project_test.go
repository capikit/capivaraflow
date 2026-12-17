package native

import (
	"context"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/userdata"
)

// tableCtx is a fakeCtx that runs inside a workflow of a project and has
// the workspace's tables.
type tableCtx struct {
	fakeCtx
	data    *userdata.Store
	project string
}

func (c *tableCtx) Tables() (*userdata.Store, error) { return c.data, nil }
func (c *tableCtx) ProjectID() string                { return c.project }

// A table a step creates on its first run goes into the project of the
// workflow that writes it; an existing table stays where it is.
func TestTableStepCreatesTheTableInTheWorkflowsProject(t *testing.T) {
	data := userdata.New(t.TempDir())
	defer data.Close()
	for _, n := range []nodes.Node{tableInsert(), tableUpsert()} {
		name := map[string]string{"table.insert": "sales", "table.upsert": "rates"}[n.Descriptor().Type]
		c := &tableCtx{fakeCtx: fakeCtx{desc: n.Descriptor(), params: map[string]any{"table": name, "key": "coin"},
			in: []domain.Item{{"coin": "usd", "price": 5.1}}}, data: data, project: "p-billing"}
		if _, err := n.Execute(c); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		tb, err := data.GetTable(context.Background(), "ws", name)
		if err != nil || tb.ProjectID != "p-billing" {
			t.Fatalf("%s: %+v %v", name, tb, err)
		}
		// A second run from a workflow of another project leaves it there.
		c.project = "p-other"
		if _, err := n.Execute(c); err != nil {
			t.Fatal(err)
		}
		if tb, _ := data.GetTable(context.Background(), "ws", name); tb.ProjectID != "p-billing" {
			t.Fatalf("%s moved: %+v", name, tb)
		}
	}
}
