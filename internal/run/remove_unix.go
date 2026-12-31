//go:build !windows

package run

func isSharingViolation(error) bool { return false }

func isTransientMkdirError(error) bool { return false }
