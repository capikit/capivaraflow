//go:build unix

package store

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// folderLock locks the folder of a database file; nothing is written.
func folderLock(path string) (try func() (bool, error), unlock func()) {
	var dir *os.File
	try = func() (bool, error) {
		if dir == nil {
			f, err := os.Open(filepath.Dir(path))
			if err != nil {
				return false, err
			}
			dir = f
		}
		err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EINTR) {
			return false, nil
		}
		return err == nil, err
	}
	return try, func() {
		if dir != nil {
			dir.Close()
		}
	}
}
