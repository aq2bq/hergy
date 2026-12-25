package main

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"
	"testing"
)

// checkBoundaryComparisons rejects two comparisons that restate a domain rule
// outside its owner without touching a marked observation type: the wire text
// of a Rex status, and the caller's own pane.
func checkBoundaryComparisons(t *testing.T, positions *token.FileSet, pkg architecturePackage, file *ast.File) {
	t.Helper()
	short, ok := strings.CutPrefix(pkg.path, internalImportPrefix)
	if !ok || frozenOrWire(short) {
		return
	}
	for node := range ast.Preorder(file) {
		binary, ok := node.(*ast.BinaryExpr)
		if !ok {
			continue
		}
		if short == "cli" && ranksReading(pkg.info, binary) {
			t.Errorf("%s: the command line ranks rows by a field of a reading. Have the application or the owning domain value return the chosen row or the order, and print it here.",
				positions.Position(binary.Pos()))
			continue
		}
		if binary.Op != token.EQL && binary.Op != token.NEQ {
			continue
		}
		for _, sides := range [][2]ast.Expr{{binary.X, binary.Y}, {binary.Y, binary.X}} {
			value, other := unconverted(pkg.info, sides[0]), unconverted(pkg.info, sides[1])
			if statusField(value) && nonEmptyString(other) {
				t.Errorf("%s: compares the wire text of a Rex status. Convert it with the context's adapter (staffing/rexadapter.MemberReadiness, turntaking/rexadapter.ActivityState, or recovery/rexadapter.ReadinessReport) and let the owning domain value choose, count, and order the members in its plan or reading.",
					positions.Position(binary.Pos()))
				break
			}
			if !observationDomain(pkg.path) && callsCurrentPane(value) && !emptyString(other) {
				t.Errorf("%s: compares a pane with the caller's own pane. Pass the caller to the owning domain value (such as Launch.RequestReplacement, Launch.PlanDown, or PaneCloseOrder) and use its answer; do not restate what the caller's pane may not do.",
					positions.Position(binary.Pos()))
				break
			}
		}
	}
}

// Frozen writers reproduce an old version, rexclient owns the wire text, and
// agentcli reads the status text of an agent's own transcript, not of Rex.
func frozenOrWire(short string) bool {
	return short == "rexclient" || strings.HasPrefix(short, "agentcli") || strings.Contains(short, "/internal/v0")
}

func unconverted(info types.Info, expr ast.Expr) ast.Expr {
	for {
		expr = ast.Unparen(expr)
		call, ok := expr.(*ast.CallExpr)
		if !ok || len(call.Args) != 1 || !info.Types[call.Fun].IsType() {
			return expr
		}
		expr = call.Args[0]
	}
}

func statusField(expr ast.Expr) bool {
	selector, ok := expr.(*ast.SelectorExpr)
	return ok && selector.Sel.Name == "Status"
}

func callsCurrentPane(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	switch fn := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		return fn.Name == "CurrentPane"
	case *ast.SelectorExpr:
		return fn.Sel.Name == "CurrentPane"
	}
	return false
}

func nonEmptyString(expr ast.Expr) bool {
	literal, ok := expr.(*ast.BasicLit)
	return ok && literal.Kind == token.STRING && !emptyString(expr)
}

func emptyString(expr ast.Expr) bool {
	literal, ok := expr.(*ast.BasicLit)
	return ok && literal.Kind == token.STRING && (literal.Value == `""` || literal.Value == "``")
}

// ranksReading reports an ordered comparison of a field read from a value
// that another hergy package made. A comparison with a literal only asks
// whether to print a line.
func ranksReading(info types.Info, binary *ast.BinaryExpr) bool {
	switch binary.Op {
	case token.LSS, token.GTR, token.LEQ, token.GEQ:
	default:
		return false
	}
	for _, sides := range [][2]ast.Expr{{binary.X, binary.Y}, {binary.Y, binary.X}} {
		selector, ok := ast.Unparen(sides[0]).(*ast.SelectorExpr)
		if _, literal := ast.Unparen(sides[1]).(*ast.BasicLit); !ok || literal {
			continue
		}
		selection := info.Selections[selector]
		if selection == nil || selection.Kind() != types.FieldVal {
			continue
		}
		if pkg := selection.Obj().Pkg(); pkg != nil && strings.HasPrefix(pkg.Path(), internalImportPrefix) && pkg.Path() != internalImportPrefix+"cli" {
			return true
		}
	}
	return false
}
