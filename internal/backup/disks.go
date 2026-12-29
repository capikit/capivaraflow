package backup

// Disk says how full the disk under a folder is.
type Disk struct {
	Path string `json:"path"`
	Used uint64 `json:"used"`
	Free uint64 `json:"free"` // what this server can still write
}

// Disks reports the disk of the server's data and, when backups are kept on
// another one, that one after it. Nothing where the system does not say.
func (m *Manager) Disks() []Disk {
	out, seen := []Disk{}, map[uint64]bool{}
	for _, dir := range []string{m.DataDir, m.Dir} {
		if d, id, ok := diskOf(dir); ok && !seen[id] {
			seen[id] = true
			out = append(out, d)
		}
	}
	return out
}
