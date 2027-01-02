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

func lock(path string) (os.FileInfo, error) {
	deadline := time.Now().Add(staleLock + 5*time.Second)
	for {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0666)
		if err == nil {
			_, writeErr := f.WriteString(strconv.Itoa(os.Getpid()))
			owner, statErr := f.Stat()
			closeErr := f.Close()
			if writeErr != nil || statErr != nil || closeErr != nil {
				safepath.Unlink(path)
				return nil, errors.Join(writeErr, statErr, closeErr)
			}
			return owner, nil
		}
		busy := errors.Is(err, os.ErrExist) || errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EBUSY)
		if !busy || time.Now().After(deadline) {
			return nil, err
		}
		info, err := os.Lstat(path)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return nil, safepath.ErrSymlink
			}
			if err := safepath.Check(path); err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, os.ErrPermission) {
				return nil, err
			}
			if time.Since(info.ModTime()) > staleLock {
				if err := removeLock(path, info, true); err != nil && !errors.Is(err, os.ErrNotExist) {
					return nil, err
				}
			}
		} else if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, os.ErrPermission) {
			return nil, err
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func removeLock(path string, owner os.FileInfo, stale bool) error {
	current, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !os.SameFile(owner, current) {
		return errors.New("File lock changed owners")
	}
	if stale && time.Since(current.ModTime()) <= staleLock {
		return nil
	}
	return safepath.Unlink(path)
}

func WithFileLock(path string, write func() error) (err error) {
	if err := safepath.Check(path); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0777); err != nil {
		return err
	}
	name := path + ".lock"
	owner, err := lock(name)
	if err != nil {
		return err
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				current, err := os.Lstat(name)
				if err == nil && os.SameFile(owner, current) {
					now := time.Now()
					_ = os.Chtimes(name, now, now)
				}
			}
		}
	}()
	defer func() {
		close(stop)
		<-done
		if removeErr := removeLock(name, owner, false); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) && err == nil {
			err = removeErr
		}
	}()
	return write()
}
