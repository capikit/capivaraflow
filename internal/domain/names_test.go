package domain

import "testing"

// A name finds its one thing, whatever its capitals; a name two things have
// finds neither, and is not written in place of an id.
func TestNames(t *testing.T) {
	n := Names{What: "workflow"}
	if _, err := n.ID("Report"); err == nil {
		t.Error("nothing has a name yet")
	}
	n.Add("w1", "Report")
	n.Add("w2", "Invoice")
	n.Add("w3", "invoice")
	n.Add("w4", "w1") // named like the id of another
	for ref, want := range map[string]string{"w1": "w1", " report ": "w1", "w2": "w2", "Invoice": "Invoice", "gone": "gone"} {
		if got := n.OrSame(ref); got != want {
			t.Errorf("%q is %q, not %q", ref, got, want)
		}
	}
	for id, want := range map[string]string{"w1": "Report", "w2": "w2", "w4": "w4", "gone": "gone"} {
		if got := n.Name(id); got != want {
			t.Errorf("the name of %q is %q, not %q", id, got, want)
		}
	}
	if _, err := n.ID("invoice"); err == nil || err.Error() != `2 workflows are named "invoice"; use the id` {
		t.Error(err)
	}
}
