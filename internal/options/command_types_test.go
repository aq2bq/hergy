package options

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestEveryCommandInputHasASpec(t *testing.T) {
	registered := map[string]string{}
	for i := range specs {
		spec := &specs[i]
		cmd, err := Parse(argvOf(spec, len(spec.Args), nil))
		if err != nil {
			t.Fatalf("parse %s: %v", spec.Name, err)
		}
		name := reflect.TypeOf(cmd).Elem().Name()
		if other, exists := registered[name]; exists {
			t.Errorf("commands %s and %s share input type %s", other, spec.Name, name)
		}
		registered[name] = spec.Name
	}

	// Help is synthesized by Read for the help flag, aliases and empty argv.
	registered["Help"] = "help"
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	positions := token.NewFileSet()
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(positions, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			method, ok := decl.(*ast.FuncDecl)
			if !ok || method.Name.Name != "command" || method.Recv == nil {
				continue
			}
			receiver := method.Recv.List[0].Type
			if pointer, ok := receiver.(*ast.StarExpr); ok {
				receiver = pointer.X
			}
			name := receiver.(*ast.Ident).Name
			if _, exists := registered[name]; !exists {
				t.Errorf("%s: command input %s has no Spec row", positions.Position(method.Pos()), name)
			}
		}
	}
}
