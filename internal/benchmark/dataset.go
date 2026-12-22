package benchmark

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	maxRecord  = 1 << 20
	maxDataset = 64 << 20
)

type datasetManifest struct {
	SchemaVersion int          `json:"schema_version"`
	ID            string       `json:"id"`
	Version       string       `json:"version"`
	Cases         []caseRecord `json:"cases"`
}

type caseRecord struct {
	ID      string `json:"id"`
	Stratum string `json:"stratum"`
	Split   string `json:"split"`
	Input   string `json:"input_sha256"`
	Answer  string `json:"answer_sha256"`
}

var datasetSchema = compile("dataset")

func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func readManifest(r io.Reader, pin Pin) (datasetManifest, error) {
	b, e := bounded(r, maxDocument)
	if e != nil {
		return datasetManifest{}, e
	}
	if digest(b) != pin.SHA256 {
		return datasetManifest{}, ErrInvalid
	}
	var m datasetManifest
	if e = decode(b, datasetSchema, &m); e != nil {
		return datasetManifest{}, e
	}
	if m.ID != pin.ID || m.Version != pin.Version {
		return datasetManifest{}, ErrInvalid
	}
	ids := make(map[string]bool)
	splits := make(map[string]string)
	for _, c := range m.Cases {
		// Avoid aliases on case-insensitive filesystems, even on a Linux producer.
		key := strings.ToLower(c.ID)
		if ids[key] || splits[c.Input] != "" && splits[c.Input] != c.Split {
			return datasetManifest{}, ErrInvalid
		}
		ids[key] = true
		splits[c.Input] = c.Split
	}
	return m, nil
}

// Dataset and Answers are held by the controller and verifier respectively.
// No resolver, ID list, path, digest or answer accompanies the candidate input.
type Dataset struct {
	pin    Pin
	split  string
	order  []string
	strata map[string]string
	inputs map[string][]byte
}
type Answers struct {
	pin    Pin
	values map[string][]byte
}

func (d Dataset) IDs() []string                      { return append([]string(nil), d.order...) }
func (d Dataset) Input(id string) ([]byte, error)    { return copyRecord(d.inputs, id) }
func (a Answers) Expected(id string) ([]byte, error) { return copyRecord(a.values, id) }

func copyRecord(records map[string][]byte, id string) ([]byte, error) {
	b, ok := records[id]
	if !ok {
		return nil, ErrInvalid
	}
	return bytes.Clone(b), nil
}

func openStore(path string) (*os.Root, error) {
	info, e := os.Lstat(filepath.Clean(path))
	if e != nil || !info.IsDir() || path == "" {
		return nil, ErrInvalid
	}
	root, e := os.OpenRoot(path)
	if e != nil {
		return nil, e
	}
	opened, e := root.Stat(".")
	if e != nil || !os.SameFile(info, opened) {
		root.Close()
		return nil, ErrInvalid
	}
	return root, nil
}

func distinct(a, b string) bool {
	x, e := filepath.EvalSymlinks(a)
	if e != nil {
		return false
	}
	y, e := filepath.EvalSymlinks(b)
	if e != nil {
		return false
	}
	x, e = filepath.Abs(x)
	if e != nil {
		return false
	}
	y, e = filepath.Abs(y)
	if e != nil {
		return false
	}
	// Reject roots that contain one another, including case-folded aliases.
	x, y = strings.ToLower(x), strings.ToLower(y)
	return x != y && !strings.HasPrefix(x, y+"/") && !strings.HasPrefix(y, x+"/") && x != "/" && y != "/"
}

// Filenames are derived from validated flat IDs, never from supplied paths.
func readRecord(root *os.Root, id, want string, remaining *int) ([]byte, error) {
	name := id + ".data"
	before, e := root.Lstat(name)
	if e != nil || !before.Mode().IsRegular() {
		return nil, ErrInvalid
	}
	f, e := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !os.SameFile(before, info) || !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Nlink != 1 {
		return nil, ErrInvalid
	}
	b, e := bounded(f, int64(min(*remaining, maxRecord)))
	if e != nil || digest(b) != want {
		return nil, ErrInvalid
	}
	*remaining -= len(b)
	return b, nil
}

// Resolve verifies the entire pin, including the unselected split, but retains
// only the selected records in manifest order. No later file reopen is needed.
func (d Definition) Resolve(r io.Reader, inputs, answers string) (Dataset, Answers, error) {
	m, e := readManifest(r, d.Dataset)
	if e != nil {
		return Dataset{}, Answers{}, e
	}
	if !distinct(inputs, answers) {
		return Dataset{}, Answers{}, ErrInvalid
	}
	in, e := openStore(inputs)
	if e != nil {
		return Dataset{}, Answers{}, e
	}
	defer in.Close()
	out, e := openStore(answers)
	if e != nil {
		return Dataset{}, Answers{}, e
	}
	defer out.Close()
	ds := Dataset{strata: map[string]string{}, pin: d.Dataset, split: d.Schedule.Split, inputs: map[string][]byte{}}
	expected := Answers{pin: d.Dataset, values: map[string][]byte{}}
	remaining := maxDataset
	for _, c := range m.Cases {
		input, e := readRecord(in, c.ID, c.Input, &remaining)
		if e != nil {
			return Dataset{}, Answers{}, e
		}
		answer, e := readRecord(out, c.ID, c.Answer, &remaining)
		if e != nil {
			return Dataset{}, Answers{}, e
		}
		if c.Split == d.Schedule.Split {
			ds.order = append(ds.order, c.ID)
			ds.inputs[c.ID] = input
			ds.strata[c.ID] = c.Stratum
			expected.values[c.ID] = answer
		}
	}
	if len(ds.order) == 0 {
		return Dataset{}, Answers{}, ErrInvalid
	}
	return ds, expected, nil
}
