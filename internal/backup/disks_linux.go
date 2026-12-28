package backup

import "golang.org/x/sys/unix"

// diskOf reads how full the disk of a folder is, and which disk it is.
func diskOf(dir string) (d Disk, id uint64, ok bool) {
	var fs unix.Statfs_t
	var st unix.Stat_t
	if unix.Statfs(dir, &fs) != nil || unix.Stat(dir, &st) != nil {
		return Disk{}, 0, false
	}
	block := uint64(fs.Bsize)
	return Disk{Path: dir, Used: (fs.Blocks - fs.Bfree) * block, Free: fs.Bavail * block}, st.Dev, true
}
