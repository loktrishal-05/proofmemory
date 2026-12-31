//go:build windows

package cli

import (
	"os"
	"syscall"
)

func isTTY(f *os.File) bool {
	if f == nil {
		return false
	}
	var mode uint32
	return syscall.GetConsoleMode(syscall.Handle(f.Fd()), &mode) == nil
}
