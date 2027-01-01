package cli

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// Hold the validated directory open for the entire operation. The artifact
// itself may be created by the child, so open it only when taking a digest.
type artifactBinding struct {
	dir  *os.Root
	name string
}

func bindArtifact(path, name string) (artifactBinding, error) {
	if name == "" {
		return artifactBinding{}, nil
	}
	if !filepath.IsLocal(name) {
		return artifactBinding{}, usage
	}
	dir, e := os.OpenRoot(path)
	if e != nil {
		return artifactBinding{}, usage
	}
	a := artifactBinding{dir: dir, name: name}
	if !a.current() {
		a.close()
		return artifactBinding{}, usage
	}
	return a, nil
}

func (a artifactBinding) close() {
	if a.dir != nil {
		a.dir.Close()
	}
}

// A renamed directory remains readable through its handle. Require the
// original canonical path to still name it, even for identical file bytes.
func (a artifactBinding) current() bool {
	path := a.dir.Name()
	real, e := filepath.EvalSymlinks(path)
	if e != nil || real != path {
		return false
	}
	original, e := a.dir.Stat(".")
	if e != nil {
		return false
	}
	current, e := os.Lstat(path)
	return e == nil && os.SameFile(original, current)
}

func (a artifactBinding) digest() string {
	if a.dir == nil || !a.current() {
		return ""
	}
	f, e := a.dir.OpenFile(a.name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if e != nil {
		return ""
	}
	defer f.Close()
	if info, e := f.Stat(); e != nil || !info.Mode().IsRegular() {
		return ""
	}
	h := sha256.New()
	if _, e = io.Copy(h, f); e != nil || !a.current() {
		return ""
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}
