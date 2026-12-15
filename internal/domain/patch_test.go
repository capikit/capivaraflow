package domain

import "testing"

func TestPatchErrorHandling(t *testing.T) {
	retry, on := 9, true
	g, _, err := ApplyPatch(Graph{}, []PatchOp{{Op: "add_node", ID: "a", Type: "http.request", Name: "Call", RetryOnFail: &retry, ContinueOnFail: &on}})
	if err != nil {
		t.Fatal(err)
	}
	if n := g.Node("a"); n.RetryOnFail != 4 || !n.ContinueOnFail {
		t.Fatalf("add: %+v", n)
	}
	zero, off := 0, false
	g, _, err = ApplyPatch(g, []PatchOp{{Op: "update_node", ID: "a", RetryOnFail: &zero, ContinueOnFail: &off}})
	if err != nil {
		t.Fatal(err)
	}
	if n := g.Node("a"); n.RetryOnFail != 0 || n.ContinueOnFail {
		t.Fatalf("update: %+v", n)
	}
}
