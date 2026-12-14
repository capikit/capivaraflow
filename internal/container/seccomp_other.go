//go:build linux && !amd64 && !arm64

package container

import "errors"

func applySeccomp() error {
	return errors.New("no seccomp filter for this architecture")
}
