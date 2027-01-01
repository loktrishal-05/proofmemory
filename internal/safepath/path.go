// Package safepath ports FlakeLedger's src/safe-path.ts.
// Copyright 2026 Loktrishal k. Apache-2.0.
package safepath

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

var ErrHardLink = errors.New("refusing a hard-linked file")
var ErrSymlink = errors.New("Symbolic link in path")

// TrackableGitDir reports whether dir is inside the checkout without a .git
// component. Resolve paths to account for links and Windows short names.
func TrackableGitDir(repo, dir string) bool {
	if resolved, err := filepath.EvalSymlinks(repo); err == nil {
		repo = resolved
	}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	rel, err := filepath.Rel(repo, dir)
	if err != nil || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return !slices.Contains(strings.Split(rel, string(filepath.Separator)), ".git")
}

func SafePath(base, untrusted string) (string, error) {
	trimmed := strings.TrimFunc(untrusted, func(r rune) bool {
		return r == '\ufeff' || (unicode.IsSpace(r) && r != '\u0085')
	})
	if trimmed == "" || strings.ContainsRune(untrusted, 0) {
		return "", errors.New("Invalid path")
	}
	for _, part := range strings.Split(strings.ReplaceAll(untrusted, `\`, "/"), "/") {
		if part == ".." {
			return "", errors.New("Invalid path")
		}
	}
	base, err := filepath.Abs(base)
	if err != nil {
		return "", err
	}
	path := filepath.Clean(untrusted)
	if !filepath.IsAbs(path) {
		volume := filepath.VolumeName(path)
		baseVolume := filepath.VolumeName(base)
		if volume != "" {
			if volume != baseVolume {
				return "", errors.New("Path outside base directory")
			}
			path = path[len(volume):]
		}
		if strings.HasPrefix(path, string(filepath.Separator)) {
			path = baseVolume + path
		} else {
			path = filepath.Join(base, path)
		}
	}
	rel, err := filepath.Rel(base, path)
	if err != nil || strings.HasPrefix(rel, "..") || !filepath.IsLocal(rel) ||
		(path != base && !strings.HasPrefix(path, base+string(filepath.Separator))) {
		return "", errors.New("Path outside base directory")
	}
	if err := checkComponents(path); err != nil {
		return "", err
	}
	return path, nil
}

// Check the base as well: ledger paths often arrive as a basename with
// .proofmemory as the base, which must not itself redirect the operation.
func checkComponents(path string) error {
	parent := filepath.Dir(path)
	if parent != path {
		if err := checkComponents(parent); err != nil {
			return err
		}
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if isLink(info) {
		return ErrSymlink
	}
	if info.Mode().IsRegular() {
		return checkLinks(path, info, nil)
	}
	return nil
}

func Check(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	_, err = SafePath(filepath.Dir(abs), filepath.Base(abs))
	return err
}

// Open never truncates before checking the handle. Callers recovering a
// torn suffix use File.Truncate on the checked handle.
func Open(path string, flags int) (*os.File, error) {
	if flags&os.O_TRUNC != 0 {
		return nil, errors.New("unchecked truncation")
	}
	if err := Check(path); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	file, err := root.OpenFile(filepath.Base(path), flags, 0666)
	if err != nil {
		return nil, err
	}
	if err := validate(file, path); err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}

func validate(f *os.File, path string) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("expected a regular file")
	}
	if err := checkComponents(filepath.Dir(path)); err != nil {
		return err
	}
	named, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if isLink(named) || !os.SameFile(info, named) {
		return ErrSymlink
	}
	return checkLinks(path, info, f)
}
