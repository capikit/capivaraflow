package domain

import (
	"errors"
	"strings"
	"testing"
)

// A folder is found by its path before its name, so the path that FolderPath
// gives always leads back to the same folder.
func TestFindFolder(t *testing.T) {
	fs := []Folder{{ID: "a", Name: "Reports"}, {ID: "b", Name: "Daily", ParentID: "a"}, {ID: "c", Name: "Daily"},
		{ID: "d", Name: "Old", ParentID: "a"}, {ID: "e", Name: "Notes", ParentID: "a"}, {ID: "f", Name: "Notes", ParentID: "d"}}
	for ref, want := range map[string]string{"Daily": "c", "reports/daily": "b", "/Reports/Daily/": "b", "Old": "d", "f": "f", " Reports ": "a"} {
		if got, err := FindFolder(fs, ref); err != nil || got.ID != want {
			t.Errorf("%q: %q %v, want %q", ref, got.ID, err, want)
		}
	}
	for _, f := range fs {
		if got, err := FindFolder(fs, FolderPath(fs, f.ID)); err != nil || got.ID != f.ID {
			t.Errorf("the path of %s leads to %q %v", f.ID, got.ID, err)
		}
	}
	if _, err := FindFolder(fs, "Notes"); err == nil || !strings.Contains(err.Error(), "Reports/Notes, Reports/Old/Notes") {
		t.Errorf("a name two folders have: %v", err)
	}
	if _, err := FindFolder(fs, "Invoices"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a folder that is not there: %v", err)
	}
}
