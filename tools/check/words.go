package main

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sort"

	"github.com/aq2bq/hergy/internal/words"
)

// wordsGate uses the same pure renderer for comparisons and -write.
func (r *runner) wordsGate() error {
	outputs, err := words.Generated()
	if err != nil {
		return err
	}
	docs, err := projectedDocuments(r.root)
	if err != nil {
		return err
	}
	maps.Copy(outputs, docs)
	paths := make([]string, 0, len(outputs))
	for path := range outputs {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		if err := r.wordsOutput(path, outputs[path]); err != nil {
			return err
		}
	}
	return nil
}

func (r *runner) wordsOutput(path string, made []byte) error {
	target := filepath.Join(r.root, path)
	if r.write {
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, made, 0644)
	}
	have, err := os.ReadFile(target)
	if err != nil {
		return err
	}
	if !bytes.Equal(have, made) {
		return fmt.Errorf("%s differs from its generated output (go run ./tools/check words -write)", path)
	}
	return nil
}
