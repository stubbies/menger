package benchmark

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSplits(t *testing.T) {
	d := definition(t)
	raw := fixture(t, "dataset")
	for _, split := range []string{"development", "holdout"} {
		d.Schedule.Split = split
		ds, answers, e := d.Resolve(bytes.NewReader(raw), "testdata/inputs", "testdata/answers")
		if e != nil {
			t.Fatal(e)
		}
		ids := []string{"word", "accent"}
		hidden := "hidden"
		if split == "holdout" {
			ids = []string{"hidden"}
			hidden = "word"
		}
		if !slices.Equal(ds.IDs(), ids) {
			t.Fatal(ds.IDs())
		}
		if _, e = ds.Input(hidden); e == nil {
			t.Fatal("foreign split")
		}
		if _, e = answers.Expected(hidden); e == nil {
			t.Fatal("foreign answer")
		}
		if split == "development" {
			input, e := ds.Input("word")
			if e != nil || string(input) != "hello\n" {
				t.Fatal(e)
			}
			expected, e := answers.Expected("word")
			if e != nil || string(expected) != "HELLO\n" {
				t.Fatal(e)
			}
			input[0] = 'X'
			ds.IDs()[0] = "hidden"
			second, _ := ds.Input("word")
			if string(second) != "hello\n" || ds.IDs()[0] != "word" {
				t.Fatal("mutable snapshot")
			}
		}
	}
}

func TestManifest(t *testing.T) {
	d := definition(t)
	raw := fixture(t, "dataset")
	m, e := readManifest(bytes.NewReader(raw), d.Dataset)
	if e != nil {
		t.Fatal(e)
	}
	roundTrip(t, raw, m)
	if _, e = readManifest(bytes.NewReader(append(raw, ' ')), d.Dataset); e == nil {
		t.Fatal("manifest digest")
	}
	for name, edit := range map[string]func(*datasetManifest){
		"duplicate":  func(v *datasetManifest) { v.Cases[1].ID = v.Cases[0].ID },
		"alias":      func(v *datasetManifest) { v.Cases[1].ID = "WORD" },
		"escape":     func(v *datasetManifest) { v.Cases[0].ID = "../escape" },
		"overlap":    func(v *datasetManifest) { v.Cases[2].Input = v.Cases[0].Input },
		"stratum":    func(v *datasetManifest) { v.Cases[1].Stratum = " " },
		"split":      func(v *datasetManifest) { v.Cases[1].Split = "training" },
		"version":    func(v *datasetManifest) { v.Version = "2.0.0" },
		"bad digest": func(v *datasetManifest) { v.Cases[1].Answer = "abc" },
	} {
		t.Run(name, func(t *testing.T) {
			var v datasetManifest
			if e := json.Unmarshal(raw, &v); e != nil {
				t.Fatal(e)
			}
			edit(&v)
			b, _ := json.Marshal(v)
			pin := d.Dataset
			pin.SHA256 = digest(b)
			if _, e := readManifest(bytes.NewReader(b), pin); e == nil {
				t.Fatal("accepted invalid manifest")
			}
		})
	}
}

func TestRecords(t *testing.T) {
	d := definition(t)
	raw := fixture(t, "dataset")
	if _, _, e := d.Resolve(bytes.NewReader(raw), "testdata/inputs", "testdata/inputs"); e == nil {
		t.Fatal("shared store")
	}
	for _, kind := range []string{"changed input", "changed answer", "oversized", "symlink", "hard link", "directory link"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			if e := os.CopyFS(root, os.DirFS("testdata")); e != nil {
				t.Fatal(e)
			}
			inputs, answers := filepath.Join(root, "inputs"), filepath.Join(root, "answers")
			target := filepath.Join(inputs, "word.data")
			if kind == "changed answer" {
				target = filepath.Join(answers, "word.data")
			}
			var e error
			switch kind {
			case "symlink", "hard link":
				external := filepath.Join(t.TempDir(), "copy")
				if e = os.WriteFile(external, []byte("hello\n"), 0600); e != nil {
					t.Fatal(e)
				}
				if e = os.Remove(target); e != nil {
					t.Fatal(e)
				}
				if kind == "symlink" {
					e = os.Symlink(external, target)
				} else {
					e = os.Link(external, target)
				}
			case "directory link":
				alias := filepath.Join(root, "alias")
				e = os.Symlink(inputs, alias)
				inputs = alias
			case "oversized":
				content := make([]byte, maxRecord+1)
				e = os.WriteFile(target, content, 0600)
				b := change(t, raw, digest([]byte("hello\n")), digest(content))
				def := d
				def.Dataset.SHA256 = digest(b)
				if e != nil {
					t.Fatal(e)
				}
				if _, _, e = def.Resolve(bytes.NewReader(b), inputs, answers); e == nil {
					t.Fatal("oversized valid digest")
				}
				return
			default:
				e = os.WriteFile(target, []byte("changed"), 0600)
			}
			if e != nil {
				t.Fatal(e)
			}
			if _, _, e = d.Resolve(bytes.NewReader(raw), inputs, answers); e == nil {
				t.Fatal("accepted")
			}
		})
	}
}
