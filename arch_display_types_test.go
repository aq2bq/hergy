package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func checkDisplayTypeOwners(t *testing.T) {
	t.Helper()
	display := declaredTypePaths(t, "internal/display")
	web := declaredTypePaths(t, "internal/web")
	for _, name := range slices.Sorted(maps.Keys(display)) {
		if path := web[name]; path != "" {
			t.Errorf("%s redeclares %s from %s; use display.%s directly", path, name, display[name], name)
		}
	}
	// These former Web names have canonical types with different names.
	for name, owner := range map[string]string{
		"HQWorkspace":  "hqprogress.Workspace",
		"HQTab":        "hqprogress.Tab",
		"HQLaunch":     "hqprogress.Launch",
		"HQLaunchStep": "hqprogress.Step",
		"HQWaiting":    "hqprogress.Waiting",
		"HQStopped":    "display.HQDown",
	} {
		if path := web[name]; path != "" {
			t.Errorf("%s redeclares %s; use %s directly", path, name, owner)
		}
	}
}

func declaredTypePaths(t *testing.T, dir string) map[string]string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	types := make(map[string]string)
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			list, ok := decl.(*ast.GenDecl)
			if !ok || list.Tok != token.TYPE {
				continue
			}
			for _, spec := range list.Specs {
				types[spec.(*ast.TypeSpec).Name.Name] = path
			}
		}
	}
	return types
}
