package storage

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
)

const filename = "menger.db"

func StateDir(home string) (string, error) {
	if !filepath.IsAbs(home) || filepath.Clean(home) == "/" {
		return "", os.ErrPermission
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "menger"), nil
	case "linux":
		return filepath.Join(home, ".local", "share", "menger"), nil
	default:
		return "", errors.ErrUnsupported
	}
}

func owned(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Geteuid()
}

// Validate each parent before creating its child. Treat the home and its
// ancestors as trusted, but never follow links beneath it.
func prepare(home string) (string, error) { return resolve(home, true) }

func resolve(home string, create bool) (string, error) {
	dir, e := StateDir(home)
	if e != nil {
		return "", e
	}
	parent := filepath.Dir(dir)
	for _, path := range []string{filepath.Clean(home), filepath.Dir(parent), parent, dir} {
		if create && path != filepath.Clean(home) {
			if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
				return "", err
			}
		}
		info, err := os.Lstat(path)
		if err != nil {
			return "", err
		}
		if !info.IsDir() || !owned(info) || info.Mode().Perm()&0022 != 0 || path == dir && info.Mode().Perm() != 0700 {
			return "", os.ErrPermission
		}
	}
	return filepath.Join(dir, filename), nil
}

func checkFile(path string) error {
	info, e := os.Lstat(path)
	if e != nil {
		return e
	}
	if !info.Mode().IsRegular() || !owned(info) || info.Mode().Perm() != 0600 || info.Sys().(*syscall.Stat_t).Nlink != 1 {
		return os.ErrPermission
	}
	return nil
}
