package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"
)

func TestDomainSelectionBoundaries(t *testing.T) {
	code := readArchitectureCode(t)
	const source = `package app
import (
	"slices"
	"github.com/aq2bq/hergy/internal/staffing"
)
func selected(xs []staffing.MemberReadiness) []staffing.MemberReadiness {
	var out []staffing.MemberReadiness
	for _, item := range xs {
		if item.AllowsApply() {
			out = append(out, item)
		}
	}
	return out
}
func ordered(ms []int) {
	slices.SortFunc(ms, func(a, b int) int {
		return staffing.StartupTimeout(a) - staffing.StartupTimeout(b)
	})
}
`
	path := internalImportPrefix + "app"
	positions := token.NewFileSet()
	file, err := parser.ParseFile(positions, "selection.go", source, 0)
	if err != nil {
		t.Fatal(err)
	}
	info := types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Defs:       map[*ast.Ident]types.Object{},
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
	if _, err := (&types.Config{Importer: code.imports}).Check(path, positions, []*ast.File{file}, &info); err != nil {
		t.Fatal(err)
	}
	hints := map[observationType][]string{
		{internalImportPrefix + "staffing", "MemberReadiness"}: {"internal/staffing.Launch.PlanApply"},
	}
	checkObservationFile(t, positions, path, file, info, hints, nil)
}
