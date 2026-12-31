//go:build unix

package safepath

import (
	"os"
	"syscall"
)

func isLink(info os.FileInfo) bool {
	return info.Mode()&os.ModeSymlink != 0
}

func checkLinks(_ string, info os.FileInfo, _ *os.File) error {
	if info.Sys().(*syscall.Stat_t).Nlink > 1 {
		return ErrHardLink
	}
	return nil
}
