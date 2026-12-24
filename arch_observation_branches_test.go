package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const observationDirective = "//hergy:observation "

type observationType struct {
	owner string // import path of the declaring domain
	name  string
}

type observationPackage struct {
	Dir, ImportPath, Export string
	CompiledGoFiles         []string
	DepOnly                 bool
}

// Go selects the source files. Use the same build's export data as go/types'
// imports so that comparisons with inferred types and aliased constants work.
func observationPackages(t *testing.T) ([]observationPackage, types.Importer) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "-compiled", "-export",
		"-json=Dir,ImportPath,Export,CompiledGoFiles,DepOnly", "./...")
	out, err := cmd.Output()
	if err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			t.Fatalf("go list: %v\n%s", err, exit.Stderr)
		}
		t.Fatalf("go list: %v", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(out))
	exports := make(map[string]string)
	var packages []observationPackage
	for {
		var pkg observationPackage
		err := decoder.Decode(&pkg)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("decode go list: %v", err)
		}
		exports[pkg.ImportPath] = pkg.Export
		if !pkg.DepOnly {
			packages = append(packages, pkg)
		}
	}
	imports := importer.ForCompiler(token.NewFileSet(), "gc", func(path string) (io.ReadCloser, error) {
		return os.Open(exports[path])
	})
	return packages, imports
}

func checkObservationBranches(t *testing.T) {
	t.Helper()
	packages, imports := observationPackages(t)
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	positions := token.NewFileSet()
	conf := types.Config{Importer: imports}
	hints := make(map[observationType][]string)
	syntax := make(map[string][]*ast.File)
	for _, pkg := range packages {
		if observationProjection(pkg.ImportPath) {
			continue
		}
		for _, name := range pkg.CompiledGoFiles {
			if !filepath.IsAbs(name) {
				name = filepath.Join(pkg.Dir, name)
			}
			if relative, err := filepath.Rel(root, name); err == nil {
				name = relative
			}
			file, err := parser.ParseFile(positions, name, nil, parser.ParseComments|parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			syntax[pkg.ImportPath] = append(syntax[pkg.ImportPath], file)
			findObservationHints(t, imports, pkg.ImportPath, file, hints)
		}
	}
	if len(hints) == 0 {
		t.Fatal("no domain observation types found")
	}
	redefinitions := make(map[*types.TypeName]types.Type)
	typed := make(map[string]types.Info)
	for _, pkg := range packages {
		files := syntax[pkg.ImportPath]
		if len(files) == 0 {
			continue
		}
		info := types.Info{Types: make(map[ast.Expr]types.TypeAndValue), Defs: make(map[*ast.Ident]types.Object)}
		if _, err := conf.Check(pkg.ImportPath, positions, files, &info); err != nil {
			t.Fatalf("type check %s: %v", pkg.ImportPath, err)
		}
		typed[pkg.ImportPath] = info
		for _, file := range files {
			for node := range ast.Preorder(file) {
				spec, ok := node.(*ast.TypeSpec)
				if !ok || spec.Assign.IsValid() {
					continue
				}
				redefinitions[info.Defs[spec.Name].(*types.TypeName)] = info.TypeOf(spec.Type)
			}
		}
	}
	for _, pkg := range packages {
		for _, file := range syntax[pkg.ImportPath] {
			checkObservationFile(t, positions, pkg.ImportPath, file, typed[pkg.ImportPath], hints, redefinitions)
		}
	}
}

func observationProjection(path string) bool {
	short, ok := strings.CutPrefix(path, internalImportPrefix)
	if !ok {
		return false
	}
	root, child, _ := strings.Cut(short, "/")
	adapter, _, _ := strings.Cut(child, "/")
	return root == "display" || root == "statefile" ||
		(adapter == "statefile" && layerOf(short) != "")
}

func observationDomain(path string) bool {
	short, ok := strings.CutPrefix(path, internalImportPrefix)
	if !ok || strings.Contains(short, "/") {
		return false
	}
	switch layerOf(short) {
	case settingsLayer, recoveryLayer, staffingLayer, turntakingLayer:
		return true
	default:
		return false
	}
}

// A directive on a named type gives the decision functions and the purpose of
// those functions. Destinations without a package prefix are in the domain.
func findObservationHints(t *testing.T, imports types.Importer, path string, file *ast.File, hints map[observationType][]string) {
	t.Helper()
	for _, decl := range file.Decls {
		group, ok := decl.(*ast.GenDecl)
		if !ok || group.Tok != token.TYPE {
			continue
		}
		for _, spec := range group.Specs {
			named := spec.(*ast.TypeSpec)
			doc := named.Doc
			if doc == nil && len(group.Specs) == 1 {
				doc = group.Doc
			}
			if doc == nil {
				continue
			}
			for _, comment := range doc.List {
				if guide, ok := strings.CutPrefix(comment.Text, observationDirective); ok {
					if named.Assign.IsValid() || !observationDomain(path) {
						t.Fatalf("%s.%s: mark the original named type in its domain package", path, named.Name.Name)
					}
					key := observationType{path, named.Name.Name}
					hints[key] = append(hints[key], observationHint(t, imports, key, guide))
				}
			}
		}
	}
}

func observationHint(t *testing.T, imports types.Importer, key observationType, guide string) string {
	t.Helper()
	references, purpose, ok := strings.Cut(guide, " for ")
	refs := strings.Fields(references)
	if !ok || len(refs) == 0 || purpose == "" {
		t.Fatalf("%s.%s: invalid observation directive %q", key.owner, key.name, guide)
	}
	for i, ref := range refs {
		path, name, explicit := strings.Cut(ref, "/")
		if explicit {
			path = internalImportPrefix + path
		} else {
			path, name = key.owner, ref
		}
		pkg, err := imports.Import(path)
		if err != nil {
			t.Fatalf("%s.%s: import destination package: %v", key.owner, key.name, err)
		}
		if !observationFunctionExists(pkg, name) {
			t.Errorf("%s.%s: observation guidance refers to missing function %s.%s", key.owner, key.name, path, name)
		}
		refs[i] = strings.TrimPrefix(path, modulePath+"/") + "." + name
	}
	return strings.Join(refs, " or ") + " for " + purpose
}

func observationFunctionExists(pkg *types.Package, name string) bool {
	receiver, method, ok := strings.Cut(name, ".")
	if !ok {
		_, ok := pkg.Scope().Lookup(name).(*types.Func)
		return ok
	}
	typ, ok := pkg.Scope().Lookup(receiver).(*types.TypeName)
	if !ok {
		return false
	}
	member, _, _ := types.LookupFieldOrMethod(typ.Type(), true, pkg, method)
	_, ok = member.(*types.Func)
	return ok
}

func checkObservationFile(t *testing.T, positions *token.FileSet, path string, file *ast.File, info types.Info, hints map[observationType][]string, redefinitions map[*types.TypeName]types.Type) {
	for node := range ast.Preorder(file) {
		var expressions []ast.Expr
		switch node := node.(type) {
		case *ast.SwitchStmt:
			expressions = []ast.Expr{node.Tag}
		case *ast.CaseClause:
			expressions = node.List
		case *ast.IndexExpr:
			expressions = []ast.Expr{node.Index}
		case *ast.KeyValueExpr:
			expressions = []ast.Expr{node.Key}
		case *ast.BinaryExpr:
			if node.Op == token.EQL || node.Op == token.NEQ {
				expressions = []ast.Expr{node.X, node.Y}
			}
		}
		var previous observationType
		for _, expr := range expressions {
			key := observationExpression(expr, info, hints, redefinitions)
			if key == previous || key.owner == path || len(hints[key]) == 0 {
				continue
			}
			previous = key
			t.Errorf("%s: branch or lookup on %s.%s. Add the condition in %s; use internal/display for text or statefile for saved values",
				positions.Position(expr.Pos()), filepath.Base(key.owner), key.name, strings.Join(hints[key], "; "))
		}
	}
}

func observationExpression(expr ast.Expr, info types.Info, hints map[observationType][]string, redefinitions map[*types.TypeName]types.Type) observationType {
	for value := info.Types[expr]; value.IsValue(); value = info.Types[expr] {
		for typ := value.Type; typ != nil; {
			named, ok := types.Unalias(typ).(*types.Named)
			if !ok {
				break
			}
			obj := named.Obj()
			if pkg := obj.Pkg(); pkg != nil && obj.Parent() == pkg.Scope() {
				key := observationType{pkg.Path(), obj.Name()}
				if len(hints[key]) > 0 {
					return key
				}
			}
			typ = redefinitions[obj]
		}
		// Converting a reading to int for an array index still uses the reading.
		call, ok := ast.Unparen(expr).(*ast.CallExpr)
		if !ok || len(call.Args) != 1 || !info.Types[call.Fun].IsType() {
			break
		}
		expr = call.Args[0]
	}
	return observationType{}
}
