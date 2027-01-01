package skills

import (
	"crypto/rand"
	"io"
	"os"
	"syscall"
)

// Install never merges into an existing directory. An exact reinstall is
// read-only, even when other files have since been added by the operator.
func (b Bundle) Install(dest string) (err error) {
	info, e := os.Lstat(dest)
	if e != nil || !info.IsDir() || b.name == "" {
		return ErrDestination
	}
	parent, e := os.OpenRoot(dest)
	if e != nil {
		return ErrDestination
	}
	defer parent.Close()
	if e = parent.Mkdir(b.name, 0700); e != nil {
		if os.IsExist(e) && b.matches(parent) {
			return nil
		}
		return ErrDestination
	}
	defer func() {
		if err != nil {
			// Remove only the new directory, and only if empty.
			_ = parent.Remove(b.name)
		}
	}()
	dir, e := parent.OpenRoot(b.name)
	if e != nil {
		return ErrDestination
	}
	defer dir.Close()
	// Publish the entry point last so Codex never discovers the skill
	// without its explicit-invocation policy.
	if b.policy != "" {
		if dir.Mkdir("agents", 0700) != nil {
			return ErrDestination
		}
		defer func() {
			if err != nil {
				_ = dir.Remove("agents")
			}
		}()
		if e = writeNew(dir, "agents/openai.yaml", b.policy); e != nil {
			return e
		}
		defer func() {
			if err != nil {
				_ = dir.Remove("agents/openai.yaml")
			}
		}()
	}
	return writeNew(dir, "SKILL.md", b.markdown)
}

func writeNew(dir *os.Root, name, body string) error {
	// Link only complete files and never replace an existing entry.
	tmp := ".menger-" + rand.Text()
	f, e := dir.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return ErrDestination
	}
	defer dir.Remove(tmp)
	_, e = f.WriteString(body)
	if err := f.Close(); err != nil || e != nil || dir.Link(tmp, name) != nil {
		return ErrDestination
	}
	return nil
}

func (b Bundle) matches(parent *os.Root) bool {
	info, e := parent.Lstat(b.name)
	if e != nil || !info.IsDir() {
		return false
	}
	if b.policy != "" {
		info, e = parent.Lstat(b.name + "/agents")
		if e != nil || !info.IsDir() {
			return false
		}
	}
	for name, body := range b.Files() {
		info, e := parent.Lstat(name)
		if e != nil || !info.Mode().IsRegular() || info.Size() != int64(len(body)) {
			return false
		}
		f, e := parent.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if e != nil {
			return false
		}
		data, e := io.ReadAll(io.LimitReader(f, int64(len(body))+1))
		f.Close()
		if e != nil || string(data) != body {
			return false
		}
	}
	return true
}
