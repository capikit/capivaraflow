//go:build !unix

package store

// folderLock locks nothing here: a server on this system is for trying
// capivaraflow out, one at a time.
func folderLock(string) (try func() (bool, error), unlock func()) {
	return func() (bool, error) { return true, nil }, func() {}
}
