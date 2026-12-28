//go:build !linux

package backup

func diskOf(string) (Disk, uint64, bool) { return Disk{}, 0, false }
