package run

import (
	"errors"
	"syscall"
)

func isSharingViolation(err error) bool {
	const sharingViolation = syscall.Errno(32)
	return errors.Is(err, sharingViolation)
}

func isTransientMkdirError(err error) bool {
	const accessDenied = syscall.Errno(5)
	return errors.Is(err, accessDenied) || isSharingViolation(err)
}
