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
const observationProjectionDirective = "//hergy:observation-projection "

type observationType struct {
	owner string // import path of the declaring domain
	name  string
}

var rexStatusObservation = observationType{internalImportPrefix + "rexclient", "Status"}
var turnActivityObservation = observationType{internalImportPrefix + "turntaking", "ActivityState"}
var activityStateObservation = observationType{internalImportPrefix + "activity", "NodeState"}

type observationPackage struct {
	Dir             string   `json:"Dir"`
	ImportPath      string   `json:"ImportPath"`
	Export          string   `json:"Export"`
	CompiledGoFiles []string `json:"CompiledGoFiles"`
	DepOnly         bool     `json:"DepOnly"`
	Standard        bool     `json:"Standard"`
}

// Go selects the source files. Use the same build's export data as go/types'
// imports so that comparisons with inferred types and aliased constants work.
func observationPackages(t *testing.T) ([]observationPackage, []string, types.Importer) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "-compiled", "-export",
		"-json=Dir,ImportPath,Export,CompiledGoFiles,DepOnly,Standard", "./...")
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
	var standard []string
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
		if pkg.Standard && pkg.Export != "" {
			standard = append(standard, pkg.ImportPath)
		}
		if !pkg.DepOnly {
			packages = append(packages, pkg)
		}
	}
	imports := importer.ForCompiler(token.NewFileSet(), "gc", func(path string) (io.ReadCloser, error) {
		return os.Open(exports[path])
	})
	return packages, standard, imports
}

// architecturePackage holds the production syntax and type information of one package.
type architecturePackage struct {
	path  string
	files []*ast.File
	info  types.Info
}

type architectureCode struct {
	positions *token.FileSet
	imports   types.Importer
	packages  []architecturePackage
	standard  []string
}

type architectureImporter struct {
	fallback types.Importer
	checked  map[string]*types.Package
}

func (i architectureImporter) Import(path string) (*types.Package, error) {
	if pkg := i.checked[path]; pkg != nil {
		return pkg, nil
	}
	return i.fallback.Import(path)
}

func readArchitectureCode(t *testing.T) *architectureCode {
	t.Helper()
	packages, standard, exports := observationPackages(t)
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	imports := architectureImporter{fallback: exports, checked: make(map[string]*types.Package)}
	code := &architectureCode{positions: token.NewFileSet(), imports: imports, standard: standard}
	conf := types.Config{Importer: imports}
	// go list -deps prints dependencies before their consumers. Reuse the
	// checked package objects so a declaration and its uses share an identity.
	for _, pkg := range packages {
		current := architecturePackage{path: pkg.ImportPath, info: types.Info{
			Types: make(map[ast.Expr]types.TypeAndValue), Defs: make(map[*ast.Ident]types.Object),
			Uses: make(map[*ast.Ident]types.Object), Selections: make(map[*ast.SelectorExpr]*types.Selection),
		}}
		for _, name := range pkg.CompiledGoFiles {
			if !filepath.IsAbs(name) {
				name = filepath.Join(pkg.Dir, name)
			}
			if relative, err := filepath.Rel(root, name); err == nil {
				name = relative
			}
			file, err := parser.ParseFile(code.positions, name, nil, parser.ParseComments|parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			current.files = append(current.files, file)
		}
		if len(current.files) == 0 {
			continue
		}
		checked, err := conf.Check(pkg.ImportPath, code.positions, current.files, &current.info)
		if err != nil {
			t.Fatalf("type check %s: %v", pkg.ImportPath, err)
		}
		imports.checked[pkg.ImportPath] = checked
		code.packages = append(code.packages, current)
	}
	return code
}

func checkObservationBranches(t *testing.T, code *architectureCode) {
	t.Helper()
	hints := make(map[observationType][]string)
	redefinitions := make(map[*types.TypeName]types.Type)
	for _, pkg := range code.packages {
		for _, file := range pkg.files {
			findObservationHints(t, code.imports, pkg.path, file, hints)
			for node := range ast.Preorder(file) {
				spec, ok := node.(*ast.TypeSpec)
				if ok && !spec.Assign.IsValid() {
					redefinitions[pkg.info.Defs[spec.Name].(*types.TypeName)] = pkg.info.TypeOf(spec.Type)
				}
			}
		}
	}
	if len(hints) == 0 {
		t.Fatal("no observation types found")
	}
	if len(hints[rexStatusObservation]) == 0 {
		t.Fatal("rexclient.Status is missing its observation guidance")
	}
	hints[activityStateObservation] = []string{
		"internal/turntaking.ActivityJudgement.Responses for selecting members that need an answer",
		"internal/turntaking.JudgeActivity for activity state and member choice",
	}
	for _, pkg := range code.packages {
		for _, file := range pkg.files {
			checkObservationFile(t, code.positions, pkg.path, file, pkg.info, hints, redefinitions)
			checkCollectionDecisions(t, code.positions, pkg, file, hints)
			checkBoundaryComparisons(t, code.positions, pkg, file)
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
					key := observationType{path, named.Name.Name}
					if named.Assign.IsValid() || (!observationDomain(path) && key != rexStatusObservation) {
						t.Fatalf("%s.%s: mark the original named type in its owning package", path, named.Name.Name)
					}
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
		path, name := key.owner, ref
		if sep := strings.LastIndexByte(ref, '/'); sep >= 0 {
			path, name = internalImportPrefix+ref[:sep], ref[sep+1:]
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
	converted := observationAssignments(file, info, hints, redefinitions)
	ast.PreorderStack(file, nil, func(node ast.Node, parents []ast.Node) bool {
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
			key := observationExpression(expr, info, hints, redefinitions, converted)
			if key == previous || len(hints[key]) == 0 || allowsObservationBranch(path, key, parents) {
				continue
			}
			previous = key
			guidance := strings.Join(hints[key], ". ") + "."
			if key != rexStatusObservation {
				guidance += " Use internal/display for text or statefile for saved values."
			}
			t.Errorf("%s: branch or lookup on %s.%s. Use %s Have the owning domain value (such as Down, Record, Team, or Launch) choose, collect, and order the members or panes in its plan or reading. A per-item predicate called from an outer loop leaves the collection decision outside the domain.",
				positions.Position(expr.Pos()), filepath.Base(key.owner), key.name, guidance)
		}
		return true
	})
}

func allowsObservationBranch(path string, key observationType, parents []ast.Node) bool {
	if key != rexStatusObservation && key.owner == path {
		return true
	}
	for _, parent := range parents {
		decl, ok := parent.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if observationProjection(path) && markedObservationProjection(decl) {
			return true
		}
		if key == turnActivityObservation && decl.Recv == nil {
			return path == internalImportPrefix+"activity" && decl.Name.Name == "stateOf"
		}
		if key == rexStatusObservation && decl.Recv == nil {
			return rexStatusConversion(strings.TrimPrefix(path, internalImportPrefix), decl.Name.Name)
		}
		break
	}
	return false
}

func markedObservationProjection(decl *ast.FuncDecl) bool {
	if decl.Doc == nil {
		return false
	}
	for _, comment := range decl.Doc.List {
		if reason, ok := strings.CutPrefix(comment.Text, observationProjectionDirective); ok && strings.TrimSpace(reason) != "" {
			return true
		}
	}
	return false
}

func rexStatusConversion(pkg, function string) bool {
	switch pkg {
	case "agentcli":
		return function == "agyReady" || function == "claudeReady" || function == "openCodeReady"
	case "staffing/rexadapter/rexdriver":
		return function == "statusReport"
	case "staffing/rexadapter":
		return function == "MemberReadiness"
	case "turntaking/rexadapter":
		return function == "readiness"
	case "recovery/rexadapter":
		return function == "ReadinessReport"
	default:
		return false
	}
}

func observationExpression(expr ast.Expr, info types.Info, hints map[observationType][]string, redefinitions map[*types.TypeName]types.Type, converted map[types.Object]observationType) observationType {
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
		if key := projectedActivityState(ast.Unparen(expr), info, converted); len(hints[key]) != 0 {
			return key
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
