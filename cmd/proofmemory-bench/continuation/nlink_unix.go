//go:build !windows

package continuation

import (
	"os"
	"syscall"
)

func hasSingleLink(_ string, info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Nlink == 1
}
