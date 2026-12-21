// Package schemas supplies the trusted local schemas used by the benchmark reader.
package schemas

import (
	"embed"
	"io/fs"
)

//go:embed benchmark.json benchmark-common.json component.json dataset.json evidence.json
var definitions embed.FS

func BenchmarkFiles() fs.FS { return definitions }
