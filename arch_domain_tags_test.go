package main

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestDomainsLeaveJSONTagsToFileAdapters(t *testing.T) {
	for _, domain := range []string{"settings", "staffing", "recovery", "turntaking"} {
		t.Run(domain, func(t *testing.T) {
			dir := filepath.Join("internal", domain)
			entries, err := os.ReadDir(dir)
			if domain == "settings" && errors.Is(err, os.ErrNotExist) {
				// Settings is delivered on a separate branch.
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			positions := token.NewFileSet()
			for _, entry := range entries {
				if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
					continue
				}
				checkDomainTags(t, positions, filepath.Join(dir, entry.Name()))
			}
		})
	}
}

func checkDomainTags(t *testing.T, positions *token.FileSet, path string) {
	t.Helper()
	file, err := parser.ParseFile(positions, path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(file, func(node ast.Node) bool {
		field, ok := node.(*ast.Field)
		if !ok || field.Tag == nil {
			return true
		}
		tag, err := strconv.Unquote(field.Tag.Value)
		if err != nil {
			t.Errorf("%s: invalid struct tag: %v", positions.Position(field.Tag.Pos()), err)
			return true
		}
		if _, hasJSON := reflect.StructTag(tag).Lookup("json"); hasJSON {
			t.Errorf("%s: JSON struct tags belong in an adapter", positions.Position(field.Tag.Pos()))
		}
		return true
	})
}
