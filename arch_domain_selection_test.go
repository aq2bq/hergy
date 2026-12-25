package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"testing"
)

func TestDomainSelectionBoundaries(t *testing.T) {
	code := readArchitectureCode(t)
	const source = `package app
import (
	"slices"
	"sort"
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
func readPlans(plans []staffing.Plan, launch *staffing.Launch) {
	for _, plan := range plans {
		_ = plan.Changes()
		_, _ = launch.Invocation("member")
	}
}
func stableOrder(ms []int) {
	sort.SliceStable(ms, func(i, j int) bool {
		return staffing.StartupTimeout(ms[i]) < staffing.StartupTimeout(ms[j])
	})
}
func compareTimeouts(a, b int) int {
	return staffing.StartupTimeout(a) - staffing.StartupTimeout(b)
}
func namedOrder(ms []int) {
	slices.SortFunc(ms, compareTimeouts)
}
func localOrder(ms []int) {
	less := func(i, j int) bool {
		return staffing.StartupTimeout(ms[i]) < staffing.StartupTimeout(ms[j])
	}
	sort.Slice(ms, less)
}
func readEach(rows []interface{ Read() bool }) {
	for _, row := range rows {
		if row.Read() {
			continue
		}
	}
}
`
	path := internalImportPrefix + "app"
	pkg, file := checkDomainSelectionFixture(t, code.imports, path, source)
	hints := map[observationType][]string{
		{internalImportPrefix + "staffing", "MemberReadiness"}: {"internal/staffing.Launch.PlanApply"},
	}
	var rules []string
	for _, call := range collectionCalls(pkg, file, hints) {
		rules = append(rules, call.rule)
	}
	want := []string{"internal/staffing.MemberReadiness.AllowsApply"}
	for range 8 {
		want = append(want, "internal/staffing.StartupTimeout")
	}
	if !slices.Equal(rules, want) {
		t.Fatalf("selection calls = %v, want %v", rules, want)
	}
}

func TestScalarDomainDecisionEntrypoints(t *testing.T) {
	code := readArchitectureCode(t)
	const source = `package turntaking
import "time"
type PermissionReading struct { Since time.Time }
func LongPermissionWaitSince(since, now time.Time) time.Time { return since }
func CompareLongPermissionWaits(a, b time.Time) int { return a.Compare(b) }
func (p PermissionReading) LongWait(now time.Time) bool { return now.After(p.Since) }
func ReadPermission(p PermissionReading, now time.Time) bool { return p.LongWait(now) }
`
	pkg, file := checkDomainSelectionFixture(t, code.imports, internalImportPrefix+"turntaking", source)
	var entries []string
	for _, fn := range scalarDomainEntries(pkg, file) {
		entries = append(entries, fn.Name())
	}
	want := []string{"LongPermissionWaitSince", "CompareLongPermissionWaits"}
	if !slices.Equal(entries, want) {
		t.Fatalf("scalar entry points = %v, want %v", entries, want)
	}
}

func checkDomainSelectionFixture(t *testing.T, imports types.Importer, path, source string) (architecturePackage, *ast.File) {
	t.Helper()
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
	if _, err := (&types.Config{Importer: imports}).Check(path, positions, []*ast.File{file}, &info); err != nil {
		t.Fatal(err)
	}
	return architecturePackage{path: path, info: info}, file
}
