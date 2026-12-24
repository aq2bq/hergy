package main

import (
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const luaStatusProperty = `(?:[[:alpha:]_][[:alnum:]_]*\.)*(?:state|status)`
const luaStatusValue = `["'](?:working|blocked|error|idle|done|unknown|absent)["']`

var luaStatusComparison = regexp.MustCompile(luaStatusProperty + `\s*(?:==|~=)\s*` + luaStatusValue + "|" +
	luaStatusValue + `\s*(?:==|~=)\s*` + luaStatusProperty)

func checkRexLuaObservations(t *testing.T, code *architectureCode) {
	t.Helper()
	for _, pkg := range code.packages {
		for _, file := range pkg.files {
			walkRexLuaStatusComparisons(pkg.path, file, pkg.info, func(pos token.Pos, comparison string) {
				t.Errorf("%s: Lua branches on %q. Put readiness decisions in internal/staffing or internal/turntaking. The Rex prompt may only recheck readiness and its receipt with the same foreground and input.",
					code.positions.Position(pos), comparison)
			})
		}
	}
}

func walkRexLuaStatusComparisons(path string, file *ast.File, info types.Info, report func(token.Pos, string)) {
	ast.PreorderStack(file, nil, func(node ast.Node, parents []ast.Node) bool {
		expr, ok := node.(ast.Expr)
		if !ok {
			return true
		}
		switch expr.(type) {
		case *ast.BasicLit, *ast.BinaryExpr, *ast.ParenExpr:
		default:
			return true
		}
		value := info.Types[expr].Value
		if value == nil || value.Kind() != constant.String {
			return true
		}
		script := constant.StringVal(value)
		if !strings.Contains(script, "rex.") {
			return true
		}
		reviewed := reviewedPromptScript(path, parents)
		for _, comparison := range unexpectedLuaStatusComparisons(script, reviewed) {
			report(expr.Pos(), comparison)
		}
		// The expression contains the whole script, including concatenated
		// literals. Skip its children so each comparison is reported once.
		return false
	})
}

func reviewedPromptScript(path string, parents []ast.Node) bool {
	if path != internalImportPrefix+"rexclient" || len(parents) != 3 {
		return false
	}
	decl, ok := parents[2].(*ast.ValueSpec)
	return ok && len(decl.Names) == 1 && decl.Names[0].Name == "rexPrompt"
}

func unexpectedLuaStatusComparisons(script string, reviewedPrompt bool) []string {
	allowed := map[string]int{}
	if reviewedPrompt {
		// The same Rex operation must check the foreground, recheck status,
		// send input, and watch for a fresh receipt from that foreground.
		allowed["state.state == \"working\""] = 1
		allowed["record.state == \"blocked\""] = 1
		allowed["record.state == \"error\""] = 1
		allowed["record.state == \"working\""] = 1
		allowed["record.state == \"idle\""] = 1
		allowed["record.state == \"done\""] = 1
	}
	var unexpected []string
	for _, comparison := range luaStatusComparison.FindAllString(script, -1) {
		comparison = strings.Join(strings.Fields(comparison), " ")
		if allowed[comparison] == 0 {
			unexpected = append(unexpected, comparison)
		} else {
			allowed[comparison]--
		}
	}
	return unexpected
}

func TestRexLuaStatusChecksAreLimitedToTheReviewedPrompt(t *testing.T) {
	const receipt = `rex.on("terminal.program_status_changed", function() if state.state == "working" then return end end)`
	if got := unexpectedLuaStatusComparisons(receipt, true); len(got) != 0 {
		t.Fatalf("prompt receipt comparison was refused: %v", got)
	}
	if got := unexpectedLuaStatusComparisons(receipt, false); len(got) != 1 {
		t.Fatalf("new script's status decision was not refused: %v", got)
	}
	if got := unexpectedLuaStatusComparisons(receipt+receipt+`if 'blocked' ~= status then return end`, true); len(got) != 2 {
		t.Fatalf("added decisions in the existing script were not refused: %v", got)
	}
}

func TestRexLuaStatusChecksReadConstantExpressions(t *testing.T) {
	const source = `package rexclient
const literal = "rex.on('event', function() if record.state == 'idle' then return end end)"
const split = "rex.on('event', function() " +
	"if record.state == 'blocked' then return end end)"
const prefix = "rex.on('event', function() "
const body = "if record.state == 'done' then return end end)"
const joined = (prefix + body)
const rexPrompt = (prefix + "if record.state == \"working\" then return end end)")
func currentPrompt() string { return rexPrompt }
`
	positions := token.NewFileSet()
	file, err := parser.ParseFile(positions, "prompt.go", source, 0)
	if err != nil {
		t.Fatal(err)
	}
	const path = internalImportPrefix + "rexclient"
	info := types.Info{Types: map[ast.Expr]types.TypeAndValue{}}
	if _, err := (&types.Config{}).Check(path, positions, []*ast.File{file}, &info); err != nil {
		t.Fatal(err)
	}
	var comparisons []string
	walkRexLuaStatusComparisons(path, file, info, func(_ token.Pos, comparison string) {
		comparisons = append(comparisons, comparison)
	})
	want := []string{"record.state == 'idle'", "record.state == 'blocked'", "record.state == 'done'"}
	if !slices.Equal(comparisons, want) {
		t.Fatalf("flagged comparisons = %q, want %q", comparisons, want)
	}
}
