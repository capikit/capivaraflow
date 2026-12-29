package backup

import (
	"path/filepath"
	"testing"
)

// The disk of the data is reported once, also when backups are kept on it.
func TestDisks(t *testing.T) {
	data := t.TempDir()
	m := &Manager{DataDir: data, Dir: data}
	got := m.Disks()
	if len(got) != 1 || got[0].Path != data || got[0].Used+got[0].Free == 0 {
		t.Errorf("disks = %+v", got)
	}
	// A folder that is not there yet leaves the other one.
	m.Dir = filepath.Join(data, "later")
	if got := m.Disks(); len(got) != 1 {
		t.Errorf("with a folder still to be made: %+v", got)
	}
	// Another file system is another disk: this one is there on every Linux.
	m.Dir = "/proc"
	if got := m.Disks(); len(got) != 2 || got[1].Path != "/proc" {
		t.Errorf("backups on another disk: %+v", got)
	}
}
