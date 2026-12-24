package main

import (
	"go/ast"
	"go/types"
	"slices"
)

type interfaceValue struct {
	concrete types.Type
	contract *types.Interface
}

// recordInterfaceValues identifies concrete domain values that production passes
// through interfaces, including any arguments used by fmt and encoding/json.
func recordInterfaceValues(file *ast.File, info types.Info, boxed map[*types.Named][]interfaceValue) {
	record := func(expr ast.Expr, target types.Type) {
		if target == nil {
			return
		}
		contract, ok := target.Underlying().(*types.Interface)
		if !ok {
			return
		}
		value := types.Unalias(info.TypeOf(expr))
		base := value
		if pointer, ok := value.(*types.Pointer); ok {
			base = types.Unalias(pointer.Elem())
		}
		named, ok := base.(*types.Named)
		if ok && !types.IsInterface(named) && named.Obj().Pkg() != nil && observationDomain(named.Obj().Pkg().Path()) {
			boxed[named] = append(boxed[named], interfaceValue{value, contract})
		}
	}

	ast.PreorderStack(file, nil, func(node ast.Node, parents []ast.Node) bool {
		switch node := node.(type) {
		case *ast.ReturnStmt:
			results := functionResults(info, parents)
			for i, value := range node.Results {
				if i < results.Len() {
					record(value, results.At(i).Type())
				}
			}
		case *ast.CallExpr:
			if info.Types[node.Fun].IsType() && len(node.Args) == 1 {
				record(node.Args[0], info.TypeOf(node.Fun))
			} else if fn := info.TypeOf(node.Fun); fn != nil {
				sig, ok := fn.Underlying().(*types.Signature)
				if !ok {
					return true
				}
				for i, arg := range node.Args {
					if sig.Variadic() && !node.Ellipsis.IsValid() && i >= sig.Params().Len()-1 {
						last := sig.Params().At(sig.Params().Len() - 1).Type()
						record(arg, last.(*types.Slice).Elem())
					} else if i < sig.Params().Len() {
						record(arg, sig.Params().At(i).Type())
					}
				}
			}
		case *ast.ValueSpec:
			for i, value := range node.Values {
				if variable := info.Defs[node.Names[i]]; variable != nil {
					record(value, variable.Type())
				}
			}
		case *ast.AssignStmt:
			for i, rhs := range node.Rhs {
				record(rhs, info.TypeOf(node.Lhs[i]))
			}
		case *ast.CompositeLit:
			recordCompositeValues(node, info, record)
		case *ast.SendStmt:
			if channel, ok := info.TypeOf(node.Chan).Underlying().(*types.Chan); ok {
				record(node.Value, channel.Elem())
			}
		}
		return true
	})
}

func functionResults(info types.Info, parents []ast.Node) *types.Tuple {
	for _, parent := range slices.Backward(parents) {
		switch fn := parent.(type) {
		case *ast.FuncDecl:
			return info.Defs[fn.Name].(*types.Func).Signature().Results()
		case *ast.FuncLit:
			return info.TypeOf(fn).Underlying().(*types.Signature).Results()
		}
	}
	return nil
}

func recordCompositeValues(lit *ast.CompositeLit, info types.Info, record func(ast.Expr, types.Type)) {
	typ := info.TypeOf(lit).Underlying()
	for i, elem := range lit.Elts {
		pair, keyed := elem.(*ast.KeyValueExpr)
		if keyed {
			elem = pair.Value
		}
		switch typ := typ.(type) {
		case *types.Array:
			record(elem, typ.Elem())
		case *types.Slice:
			record(elem, typ.Elem())
		case *types.Map:
			record(pair.Key, typ.Key())
			record(elem, typ.Elem())
		case *types.Struct:
			field := typ.Field(i)
			if keyed {
				field, _ = info.Uses[pair.Key.(*ast.Ident)].(*types.Var)
			}
			if field != nil {
				record(elem, field.Type())
			}
		}
	}
}
