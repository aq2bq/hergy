package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"
)

func TestObservationPolicyForAdapterAndProjectionFunctions(t *testing.T) {
	for _, test := range []struct {
		path, function string
		projection     bool
		allowed        bool
	}{
		{path: "display/status", function: "RowText", projection: true, allowed: true},
		{path: "display/status", function: "chooseMember"},
		{path: "recovery/statefile", function: "savePresence", projection: true, allowed: true},
		{path: "recovery/statefile", function: "approveReplacement"},
		{path: "staffing/rexadapter/rexdriver", function: "statusReport", allowed: true},
		{path: "staffing/rexadapter/rexdriver", function: "chooseMember"},
		{path: "agentcli", function: "claudeReady", allowed: true},
		{path: "agentcli", function: "chooseMember"},
		{path: "app", function: "chooseMember"},
	} {
		t.Run(test.path+"/"+test.function, func(t *testing.T) {
			fn := &ast.FuncDecl{Name: ast.NewIdent(test.function)}
			if test.projection {
				fn.Doc = &ast.CommentGroup{List: []*ast.Comment{{Text: "//hergy:observation-projection Convert a value for output."}}}
			}
			key := rexStatusObservation
			if test.path == "recovery/statefile" {
				key = observationType{internalImportPrefix + "recovery", "Presence"}
			}
			if got := allowsObservationBranch(internalImportPrefix+test.path, key, []ast.Node{fn}); got != test.allowed {
				t.Fatalf("allows observation branch = %t, want %t", got, test.allowed)
			}
		})
	}
}

func TestObservationPolicyForStatusStrings(t *testing.T) {
	const source = `package activity
type NodeState int
const Blocked NodeState = 1
func (s NodeState) Slug() string { return "blocked" }
func choose(value NodeState) bool {
	direct := value == Blocked
	inline := value.Slug() == "blocked"
	slug := value.Slug()
	copy := slug
	copied := copy == "blocked"
	return direct || inline || copied
}
`
	positions := token.NewFileSet()
	file, err := parser.ParseFile(positions, "state.go", source, 0)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{
		Types: map[ast.Expr]types.TypeAndValue{},
		Defs:  map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
	path := internalImportPrefix + "activity"
	if _, err := (&types.Config{}).Check(path, positions, []*ast.File{file}, info); err != nil {
		t.Fatal(err)
	}
	key := observationType{path, "NodeState"}
	hints := map[observationType][]string{key: {"Turn-taking"}}
	converted := observationAssignments(file, *info, hints, nil)
	want := map[string]observationType{"direct": key, "inline": key, "copied": key}
	for node := range ast.Preorder(file) {
		assign, ok := node.(*ast.AssignStmt)
		if !ok {
			continue
		}
		left := assign.Lhs[0].(*ast.Ident)
		expected, present := want[left.Name]
		if !present {
			continue
		}
		operand := assign.Rhs[0].(*ast.BinaryExpr).X
		if got := observationExpression(operand, *info, hints, nil, converted); got != expected {
			t.Errorf("%s operand observation = %+v, want %+v", left.Name, got, expected)
		}
		delete(want, left.Name)
	}
	if len(want) != 0 {
		t.Fatalf("unverified observations: %v", want)
	}
}
