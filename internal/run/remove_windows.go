package run

import (
	"errors"
	"syscall"
)

func isSharingViolation(err error) bool {
	const sharingViolation = syscall.Errno(32)
	return errors.Is(err, sharingViolation)
}
