package main

import (
	"go/ast"
	"go/constant"
	"regexp"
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
			ast.PreorderStack(file, nil, func(node ast.Node, parents []ast.Node) bool {
				literal, ok := node.(*ast.BasicLit)
				if !ok {
					return true
				}
				value := pkg.info.Types[literal].Value
				if value == nil || value.Kind() != constant.String {
					return true
				}
				script := constant.StringVal(value)
				if !strings.Contains(script, "rex.") {
					return true
				}
				reviewed := reviewedPromptScript(pkg.path, parents)
				for _, comparison := range unexpectedLuaStatusComparisons(script, reviewed) {
					t.Errorf("%s: Lua branches on %q. Put readiness decisions in internal/staffing or internal/turntaking. The Rex prompt may only recheck readiness and its receipt with the same foreground and input.",
						code.positions.Position(literal.Pos()), comparison)
				}
				return true
			})
		}
	}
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
