//go:build !linux

package oci

import "errors"

func mkfifo(string, uint32) error { return errors.New("fifo not supported") }
