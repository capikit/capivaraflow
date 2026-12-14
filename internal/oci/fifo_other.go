//go:build !linux

package oci

import "errors"

func mkfifo(string, uint32) error { return errors.New("fifo not supported") }
func mkWhiteout(string) error     { return errors.New("layers are only supported on linux") }
func markOpaque(string) error     { return errors.New("layers are only supported on linux") }
