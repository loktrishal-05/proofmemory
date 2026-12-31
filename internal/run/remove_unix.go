//go:build !windows

package run

func isSharingViolation(error) bool { return false }
