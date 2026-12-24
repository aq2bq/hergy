package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/agentcli"
)

func checkDriverKindLiterals(t *testing.T) {
	t.Helper()
	names := make(map[string]bool)
	for _, name := range agentcli.IntegratedKinds() {
		names[name] = true
	}

	positions := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		file := filepath.ToSlash(path)
		if entry.IsDir() {
			switch {
			case file == "internal/agentcli":
				return fs.SkipDir
			case path != "." && strings.HasPrefix(entry.Name(), "."):
				return fs.SkipDir
			case entry.Name() == "testdata", entry.Name() == "vendor", entry.Name() == "node_modules":
				return fs.SkipDir
			default:
				return nil
			}
		}
		if !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") {
			return nil
		}
		tree, err := parser.ParseFile(positions, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		defaultKind := scaffoldDefaultKind(file, tree)
		for node := range ast.Preorder(tree) {
			lit, ok := node.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING || lit == defaultKind {
				continue
			}
			value, err := strconv.Unquote(lit.Value)
			if err != nil {
				return err
			}
			if names[value] {
				t.Errorf("%s: registered agent kind %q belongs to the agent CLI driver", positions.Position(lit.Pos()), value)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The bundled scaffold names the kind in its initial profile.
func scaffoldDefaultKind(path string, file *ast.File) ast.Expr {
	if path != "internal/scaffold/scaffold.go" {
		return nil
	}
	for node := range ast.Preorder(file) {
		value, ok := node.(*ast.ValueSpec)
		if ok && len(value.Names) == 1 && value.Names[0].Name == "ProfileKind" && len(value.Values) == 1 {
			return value.Values[0]
		}
	}
	return nil
}
