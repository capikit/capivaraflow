//go:build !linux

package oci

import (
	"errors"
	"io/fs"
	"time"
)

var errLinuxOnly = errors.New("layers are only supported on linux")

func mkfifo(string, uint32) error              { return errLinuxOnly }
func mkWhiteout(string) (bool, error)          { return false, errLinuxOnly }
func markOpaque(string) error                  { return errLinuxOnly }
func markXWhiteouts(string) error              { return errLinuxOnly }
func lutimes(string, time.Time) error          { return errLinuxOnly }
func IsWhiteout(_ string, fi fs.FileInfo) bool { return false }
func IsOpaque(string) bool                     { return false }
func setxattr(string, string, []byte) error    { return errLinuxOnly }
func xattrs(string) map[string]string          { return nil }

type fileID struct{}

func fileIDOf(fs.FileInfo) (fileID, bool) { return fileID{}, false }
