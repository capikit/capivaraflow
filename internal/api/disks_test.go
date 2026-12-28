package api

import (
	"testing"

	"capivaraflow/internal/backup"
)

// Administrators read how full the server's disk is where they keep its
// backups, on the page and in the terminal.
func TestHowFullTheDiskIs(t *testing.T) {
	f := ctlServer(t)
	data := t.TempDir()
	f.api.Backups = &backup.Manager{DataDir: data, Dir: data, Driver: "sqlite"}
	has(t, ctlOK(t, "admin", "backup"), "Kept in "+data, "Disk of "+data+": ", " free of ")
	has(t, ctlOK(t, "admin", "backup", "-o", "json"), `"disks"`, `"free"`, `"used"`)
}
