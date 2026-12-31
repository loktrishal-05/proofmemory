package safepath

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Unlink removes a file but never a directory, even if the name changed.
func Unlink(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	return syscall.Unlink(extendedPath(abs))
}

func isLink(info os.FileInfo) bool {
	// Windows junctions are name-surrogate reparse points. Go can
	// report one as ModeIrregular instead of ModeSymlink.
	data := info.Sys().(*syscall.Win32FileAttributeData)
	return data.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

func checkLinks(path string, _ os.FileInfo, f *os.File) error {
	var info syscall.ByHandleFileInformation
	if f == nil {
		// Contending writers inspect the lock while its owner may unlink
		// it. A normal os.Open on Windows denies delete sharing.
		name, err := syscall.UTF16PtrFromString(extendedPath(path))
		if err != nil {
			return err
		}
		const share = syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE
		handle, err := syscall.CreateFile(name, 0, share, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
		if err != nil {
			return &os.PathError{Op: "open metadata", Path: path, Err: err}
		}
		defer syscall.CloseHandle(handle)
		if err := syscall.GetFileInformationByHandle(handle, &info); err != nil {
			return &os.PathError{Op: "read metadata", Path: path, Err: err}
		}
		if info.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return ErrSymlink
		}
	} else {
		raw, err := f.SyscallConn()
		if err != nil {
			return err
		}
		var queryErr error
		err = raw.Control(func(fd uintptr) {
			queryErr = syscall.GetFileInformationByHandle(syscall.Handle(fd), &info)
		})
		if err != nil {
			return err
		}
		if queryErr != nil {
			return queryErr
		}
	}
	if info.NumberOfLinks > 1 {
		return ErrHardLink
	}
	return nil
}

func extendedPath(path string) string {
	if len(path) < 248 || strings.HasPrefix(path, `\\?\`) || strings.HasPrefix(path, `\\.\`) {
		return path
	}
	if rest, ok := strings.CutPrefix(path, `\\`); ok {
		return `\\?\UNC\` + rest
	}
	return `\\?\` + path
}
