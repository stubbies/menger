package config

import (
	"bytes"
	"io"
	"log/slog"

	d "github.com/stubbies/menger/internal/diagnostics"
	"go.yaml.in/yaml/v3"
)

const MaxSize = 64 << 10

type Settings struct{ Level slog.Level }

func Decode(r io.Reader) (Settings, error) {
	invalid := d.New(d.Invalid, nil)
	b, e := io.ReadAll(io.LimitReader(r, MaxSize+1))
	if e != nil {
		return Settings{}, d.New(d.Permission, e)
	}
	if len(b) > MaxSize {
		return Settings{}, invalid
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	var doc, extra yaml.Node
	if dec.Decode(&doc) != nil || len(doc.Content) != 1 || dec.Decode(&extra) != io.EOF {
		return Settings{}, invalid
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode || root.Tag != "!!map" || root.Anchor != "" {
		return Settings{}, invalid
	}
	seen := map[string]bool{}
	var cfg Settings
	for i := 0; i < len(root.Content); i += 2 {
		k, v := root.Content[i], root.Content[i+1]
		if k.Tag != "!!str" || k.Kind != yaml.ScalarNode || v.Kind != yaml.ScalarNode || k.Anchor != "" || v.Anchor != "" || v.Style&yaml.TaggedStyle != 0 || seen[k.Value] {
			return Settings{}, invalid
		}
		seen[k.Value] = true
		switch k.Value {
		case "version":
			if v.Tag != "!!int" || v.Value != "1" {
				return Settings{}, invalid
			}
		case "log_level":
			switch v.Value {
			case "debug":
				cfg.Level = slog.LevelDebug
			case "info":
			case "warn":
				cfg.Level = slog.LevelWarn
			case "error":
				cfg.Level = slog.LevelError
			default:
				return Settings{}, invalid
			}
		default:
			return Settings{}, invalid
		}
	}
	if !seen["version"] {
		return Settings{}, invalid
	}
	return cfg, nil
}
