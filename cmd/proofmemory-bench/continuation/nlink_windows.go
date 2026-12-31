//go:build windows

package continuation

import (
	"os"
	"syscall"
)

func hasSingleLink(path string, _ os.FileInfo) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var data syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &data); err != nil {
		return false
	}
	return data.NumberOfLinks == 1 && data.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT == 0
}
