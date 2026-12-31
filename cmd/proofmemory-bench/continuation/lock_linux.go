//go:build linux

package continuation

import (
	"net"
	"os"
	"strconv"
)

// An abstract Linux socket is released even on a hard crash.
func acquireLock() (func(), error) {
	ln, err := net.Listen("unix", "\x00proofmemory-continuation-"+strconv.Itoa(os.Getuid()))
	if err != nil {
		return nil, err
	}
	return func() { _ = ln.Close() }, nil
}
