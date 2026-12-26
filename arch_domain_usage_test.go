package main

import (
	"go/ast"
	"go/types"
	"strings"
	"testing"
)

const unusedDomainFunction = "internal/turntaking.Instance.CanTell" // Calling this before dispatch would reject self-tells, a user-visible change.

type domainFunction struct {
	name   string
	fn     *types.Func
	marker bool
}

func checkDomainFunctions(t *testing.T, code *architectureCode) {
	t.Helper()
	var functions []domainFunction
	used := make(map[*types.Func]bool)
	called := make(map[string][]*types.Interface)
	markers := make(map[string][]*types.Interface)
	boxed := make(map[*types.Named][]interfaceValue)
	for _, pkg := range code.packages {
		for _, use := range pkg.info.Uses {
			if fn, ok := use.(*types.Func); ok {
				used[fn.Origin()] = true
			}
		}
		for _, file := range pkg.files {
			if observationDomain(pkg.path) {
				functions = append(functions, domainFunctions(pkg, file)...)
			}
			for node := range ast.Preorder(file) {
				if syntax, ok := node.(*ast.InterfaceType); ok {
					contract := pkg.info.TypeOf(syntax).Underlying().(*types.Interface)
					for method := range contract.Methods() {
						if !method.Exported() {
							markers[method.Name()] = append(markers[method.Name()], contract)
						}
					}
				}
				if call, ok := node.(*ast.CallExpr); ok {
					if name, contract := calledProductMethod(pkg.info, call); contract != nil {
						called[name] = append(called[name], contract)
					}
				}
			}
			recordInterfaceValues(file, pkg.info, boxed)
		}
	}
	standard := make(map[string][]*types.Interface)
	for _, path := range code.standard {
		pkg, err := code.imports.Import(path)
		if err != nil {
			t.Fatalf("read standard interfaces in %s: %v", path, err)
		}
		for _, name := range pkg.Scope().Names() {
			named, ok := pkg.Scope().Lookup(name).(*types.TypeName)
			if !ok {
				continue
			}
			iface, ok := named.Type().Underlying().(*types.Interface)
			if ok && iface.IsMethodSet() {
				for method := range iface.Methods() {
					standard[method.Name()] = append(standard[method.Name()], iface)
				}
			}
		}
	}
	errorContract := types.Universe.Lookup("error").Type().Underlying().(*types.Interface)
	standard["Error"] = append(standard["Error"], errorContract)
	for _, function := range functions {
		if function.name == unusedDomainFunction {
			if used[function.fn] {
				t.Errorf("%s is used in production, so remove its exception", function.name)
			}
			continue
		}
		if used[function.fn] || usedInterfaceMethod(function.fn, called[function.fn.Name()], boxed, true) ||
			(function.marker && implementsMethod(function.fn, markers[function.fn.Name()])) ||
			usedInterfaceMethod(function.fn, standard[function.fn.Name()], boxed, false) {
			continue
		}
		t.Errorf("%s: %s is unused in production. Use its rule through a production entry point or remove it",
			code.positions.Position(function.fn.Pos()), function.name)
	}
}

func domainFunctions(pkg architecturePackage, file *ast.File) []domainFunction {
	var functions []domainFunction
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name == "init" || fn.Name.Name == "_" {
			continue
		}
		object := pkg.info.Defs[fn.Name].(*types.Func)
		name := strings.TrimPrefix(pkg.path, modulePath+"/") + "."
		if recv := object.Signature().Recv(); recv != nil {
			name += receiverType(recv.Type()).Obj().Name() + "."
		}
		marker := !object.Exported() && fn.Body != nil && len(fn.Body.List) == 0
		functions = append(functions, domainFunction{name: name + object.Name(), fn: object, marker: marker})
	}
	return functions
}

func implementsMethod(fn *types.Func, interfaces []*types.Interface) bool {
	recv := fn.Signature().Recv()
	if recv == nil {
		return false
	}
	pointer := types.NewPointer(receiverType(recv.Type()))
	for _, contract := range interfaces {
		if types.Implements(pointer, contract) {
			return true
		}
	}
	return false
}

func calledProductMethod(info types.Info, call *ast.CallExpr) (string, *types.Interface) {
	selector, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return "", nil
	}
	selected := info.Selections[selector]
	if selected == nil || selected.Obj().Pkg() == nil ||
		!strings.HasPrefix(selected.Obj().Pkg().Path(), modulePath+"/") {
		return "", nil
	}
	contract, _ := selected.Recv().Underlying().(*types.Interface)
	return selector.Sel.Name, contract
}

// A product contract must be called and have a value supplied to that
// contract. Standard interfaces can be invoked dynamically through any.
func usedInterfaceMethod(fn *types.Func, interfaces []*types.Interface, boxed map[*types.Named][]interfaceValue, product bool) bool {
	recv := fn.Signature().Recv()
	if recv == nil {
		return false
	}
	for _, value := range boxed[receiverType(recv.Type())] {
		for _, contract := range interfaces {
			if types.Implements(value.concrete, contract) && (!product || types.Implements(value.contract, contract)) {
				return true
			}
		}
	}
	return false
}

func receiverType(typ types.Type) *types.Named {
	typ = types.Unalias(typ)
	if pointer, ok := typ.(*types.Pointer); ok {
		typ = types.Unalias(pointer.Elem())
	}
	return typ.(*types.Named)
}
