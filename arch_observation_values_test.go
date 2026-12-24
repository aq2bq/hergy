package main

import (
	"go/ast"
	"go/types"
)

// observationAssignments keeps the origin of a projected value through local
// assignments, including copies of a status string.
func observationAssignments(file *ast.File, info types.Info, hints map[observationType][]string, redefinitions map[*types.TypeName]types.Type) map[types.Object]observationType {
	converted := make(map[types.Object]observationType)
	record := func(target ast.Expr, value ast.Expr) bool {
		id, ok := target.(*ast.Ident)
		if !ok || id.Name == "_" {
			return false
		}
		object := info.ObjectOf(id)
		if object == nil || converted[object] != (observationType{}) {
			return false
		}
		key := observationExpression(value, info, hints, redefinitions, converted)
		if key == (observationType{}) {
			return false
		}
		converted[object] = key
		return true
	}
	for changed := true; changed; {
		changed = false
		for node := range ast.Preorder(file) {
			switch node := node.(type) {
			case *ast.AssignStmt:
				if len(node.Lhs) == len(node.Rhs) {
					for i, target := range node.Lhs {
						changed = record(target, node.Rhs[i]) || changed
					}
				}
			case *ast.ValueSpec:
				if len(node.Names) == len(node.Values) {
					for i, target := range node.Names {
						changed = record(target, node.Values[i]) || changed
					}
				}
			}
		}
	}
	return converted
}

// projectedActivityState recognizes Activity state carried as a string by a
// Slug method or a field of the public read model.
func projectedActivityState(expr ast.Expr, info types.Info, converted map[types.Object]observationType) observationType {
	switch expr := expr.(type) {
	case *ast.Ident:
		return converted[info.ObjectOf(expr)]
	case *ast.CallExpr:
		selector, ok := ast.Unparen(expr.Fun).(*ast.SelectorExpr)
		if ok && selector.Sel.Name == "Slug" && len(expr.Args) == 0 {
			if pkg, name := selectedObservationType(info.Selections[selector]); pkg == activityStateObservation.owner && name == "NodeState" {
				return activityStateObservation
			}
		}
	case *ast.SelectorExpr:
		if expr.Sel.Name == "State" {
			pkg, name := selectedObservationType(info.Selections[expr])
			if pkg == internalImportPrefix+"display" && (name == "ActivityNode" || name == "ActivitySummary" || name == "HQMember") {
				return activityStateObservation
			}
		}
	}
	return observationType{}
}

func selectedObservationType(selection *types.Selection) (pkg, name string) {
	if selection == nil {
		return "", ""
	}
	receiver := types.Unalias(selection.Recv())
	if pointer, ok := receiver.(*types.Pointer); ok {
		receiver = types.Unalias(pointer.Elem())
	}
	named, ok := receiver.(*types.Named)
	if !ok || named.Obj().Pkg() == nil {
		return "", ""
	}
	return named.Obj().Pkg().Path(), named.Obj().Name()
}
