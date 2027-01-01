package plugins

import (
	"context"
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"syscall"

	"github.com/stubbies/menger/internal/contracts"
)

var ErrInvalid = errors.New("invalid plugin installation")

const maxExecutable = 128 << 20

type Candidate struct {
	Manifest contracts.PluginManifest `json:"manifest"`
	Pin      string                   `json:"pin"`
	Status   string                   `json:"status"`
	Granted  []string                 `json:"granted,omitempty"`
	file     string
}

// Discover only reads direct children. Reject the entire catalog on ambiguity.
func Discover(ctx context.Context, dir string) ([]Candidate, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return nil, ErrInvalid
	}
	defer root.Close()
	d, e := root.Open(".")
	if e != nil {
		return nil, ErrInvalid
	}
	defer d.Close()
	names, e := d.Readdirnames(1025)
	if e != nil && e != io.EOF || len(names) > 1024 {
		return nil, ErrInvalid
	}
	slices.Sort(names)
	seen := map[contracts.Component]bool{}
	out := []Candidate{}
	budget := int64(512 << 20)
	for _, name := range names {
		if !strings.HasSuffix(name, ".plugin.json") {
			continue
		}
		c, err := inspect(ctx, root, name, io.Discard, &budget)
		if err != nil {
			return nil, err
		}
		if seen[c.Manifest.Component] {
			return nil, ErrInvalid
		}
		seen[c.Manifest.Component] = true
		out = append(out, c)
	}
	return out, nil
}

// Reopening with O_NOFOLLOW also protects the final component if swapped.
func regular(root *os.Root, name string, executable bool) (*os.File, error) {
	info, e := root.Lstat(name)
	if e != nil || !info.Mode().IsRegular() {
		return nil, ErrInvalid
	}
	f, e := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return nil, ErrInvalid
	}
	info, e = f.Stat()
	if e != nil || !info.Mode().IsRegular() || executable && info.Mode()&0111 == 0 {
		f.Close()
		return nil, ErrInvalid
	}
	return f, nil
}

// Hash the bytes being staged, never a pathname that will be executed later.
func inspect(ctx context.Context, root *os.Root, name string, dst io.Writer, budget *int64) (Candidate, error) {
	var c Candidate
	f, e := regular(root, name, false)
	if e != nil {
		return c, e
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, maxFrame+1))
	if e != nil || len(data) > maxFrame || json.Unmarshal(data, &c.Manifest) != nil {
		return c, ErrInvalid
	}
	exe, e := regular(root, c.Manifest.EntryPoint, true)
	if e != nil {
		return c, e
	}
	defer exe.Close()
	h := sha256.New()
	manifest := sha256.Sum256(data)
	h.Write(manifest[:])
	limit := min(*budget, maxExecutable)
	n, e := io.Copy(io.MultiWriter(h, dst), io.LimitReader(cancelReader{ctx, exe}, limit+1))
	if ctx.Err() != nil {
		return c, ctx.Err()
	}
	*budget -= n
	if e != nil || n == 0 || n > limit {
		return c, ErrInvalid
	}
	c.Pin = fmt.Sprintf("%x", h.Sum(nil))
	c.file = name
	c.Status = "disabled"
	if !slices.Contains(c.Manifest.Protocols, version) {
		c.Status = "incompatible"
	}
	return c, nil
}

// Check cancellation between local reads, including when hashing a catalog.
type cancelReader struct {
	ctx context.Context
	src io.Reader
}

func (r cancelReader) Read(b []byte) (int, error) {
	if e := r.ctx.Err(); e != nil {
		return 0, e
	}
	return r.src.Read(b)
}
