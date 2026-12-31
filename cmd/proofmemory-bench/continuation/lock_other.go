//go:build !linux

package continuation

import "errors"

func acquireLock() (func(), error) {
	return nil, errors.New("Real execution requires an unprivileged Linux user with namespaces enabled")
}
