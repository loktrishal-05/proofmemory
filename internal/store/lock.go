package store

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/loktrishal-05/proofmemory/internal/safepath"
)

const staleLock = 30 * time.Second

func lock(path string) error {
	deadline := time.Now().Add(staleLock + 5*time.Second)
	for {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0666)
		if err == nil {
			_, writeErr := f.WriteString(strconv.Itoa(os.Getpid()))
			closeErr := f.Close()
			if writeErr != nil || closeErr != nil {
				safepath.Unlink(path)
				return errors.Join(writeErr, closeErr)
			}
			return nil
		}
		busy := errors.Is(err, os.ErrExist) || errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EBUSY)
		if !busy || time.Now().After(deadline) {
			return err
		}
		info, err := os.Lstat(path)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return safepath.ErrSymlink
			}
			if err := safepath.Check(path); err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, os.ErrPermission) {
				return err
			}
			if time.Since(info.ModTime()) > staleLock {
				if err := safepath.Unlink(path); err != nil && !errors.Is(err, os.ErrNotExist) {
					return err
				}
			}
		} else if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, os.ErrPermission) {
			return err
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func WithFileLock(path string, write func() error) (err error) {
	if err := safepath.Check(path); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0777); err != nil {
		return err
	}
	name := path + ".lock"
	if err := lock(name); err != nil {
		return err
	}
	defer func() {
		if removeErr := safepath.Unlink(name); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) && err == nil {
			err = removeErr
		}
	}()
	return write()
}
