//go:build unix

package safepath

import (
	"os"
	"syscall"
)

func isLink(info os.FileInfo) bool {
	return info.Mode()&os.ModeSymlink != 0
}

// Unlink removes a file but never a directory, even if the name changed.
func Unlink(path string) error {
	return syscall.Unlink(path)
}

func checkLinks(_ string, info os.FileInfo, _ *os.File) error {
	if info.Sys().(*syscall.Stat_t).Nlink > 1 {
		return ErrHardLink
	}
	return nil
}
