//go:build !linux

package cli

func otherOwner(string) string { return "" }
