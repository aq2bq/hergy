package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"
)

// These hashes are from the corresponding source files at 2d43673e. The
// original Turn-taking copy excludes the note queue declarations after
// SignalGrace, Path, LogPath, Clear, and IsHuman. Its hashes cover the same
// retained source, including comments. Only import declarations are removed
// before hashing. The topology reader also uses the shared document qualifier.
var frozenWriterHashes = map[string]map[string]string{
	"internal/ops/internal/runningstate/internal/v017": {
		"lock_other.go": "d86fb8df238b15103f672e46716a64c81e6113924c2bc55adcea441273ee41e6",
		"lock_unix.go":  "41a032c37cad9061c47ff29f39d3492f7f9d74bbbc626d5c2b2484473a85bb98",
		"rex.go":        "6c44068eff5b9a10124e376e12aed641c8faf156f38a2baa869f50a3f6b3420e",
		"state.go":      "481fe8c77c5a1535d3deecc35564532f2635b5db19b0312a0398518daf48cfb7",
		"store.go":      "4f7d699522b46f4ca72a5f3c229fa1e1404e68d30765b1a8717215c36d9435fc",
		"topology.go":   "593c31aaf1f03f78402bba625259d53b7d1e7767665cfb799dc1c9e1c2c8e986",
	},
	"internal/ops/internal/turns/internal/v017": {
		"observations.go": "955bc3baab3f83e30f160d4a04de6e5477ee61c60320cc80227a3808b13a9198",
		"roster.go":       "7d13b63e6f70f8642c21045df8a2205b22fdc6d41d8daeb199b0a0580fd05469",
		"signals.go":      "858b8f996d5f6e9d7371f068c2debb72652a36e00453b4599df566645cdd8298",
		"state.go":        "8e354282d1591c278f522389784b886e8e0fbe722c86239087c949226fec9f7c",
		"turns.go":        "94c3e58065c3778e49b3c6fce28fbb489294f6de54742d03ad41423e6570e1ba",
	},
	"internal/recovery/statefile/internal/v017": {
		"lock_unix.go": "9201218454b2cefcfda2c306ae85971683611a7b5b908d3ff2360f0661282d01",
		"step.go":      "10044f28723580c63e8d605e8596a0e69c92712c924797e7845269ba480b8462",
		"store.go":     "7be6ce269782f04fab679af6a3268fbfb7a41d3f287199c3e812457f62484a8b",
	},
}

func TestFrozenWritersKeepTheOriginalSourceOutsideImports(t *testing.T) {
	for dir, files := range frozenWriterHashes {
		t.Run(dir, func(t *testing.T) {
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				name := entry.Name()
				if !entry.IsDir() && filepath.Ext(name) == ".go" && name != "doc.go" && files[name] == "" {
					t.Errorf("frozen source %s has no pinned hash", name)
				}
			}
			for name, want := range files {
				file := filepath.Join(dir, name)
				body, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				got := fmt.Sprintf("%x", frozenSourceHash(t, file, body))
				if got != want {
					t.Errorf("%s differs from the original writer outside imports\ngot  %s\nwant %s", name, got, want)
				}
			}
		})
	}
}

func frozenSourceHash(t *testing.T, name string, body []byte) [32]byte {
	t.Helper()
	positions := token.NewFileSet()
	file, err := parser.ParseFile(positions, name, body, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	var source []byte
	offset := 0
	for _, decl := range file.Decls {
		start := positions.PositionFor(decl.Pos(), false).Offset
		end := positions.PositionFor(decl.End(), false).Offset
		source = append(source, body[offset:start]...)
		offset = end
	}
	source = append(source, body[offset:]...)
	if filepath.ToSlash(name) == "internal/ops/internal/runningstate/internal/v017/topology.go" {
		source = bytes.Replace(source, []byte("document.Doc{"), []byte("source.Doc{"), 1)
	}
	return sha256.Sum256(source)
}
