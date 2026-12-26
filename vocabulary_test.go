package main

import (
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var oldTemplateWord = regexp.MustCompile(`(?i)[a-z0-9_-]*definition[a-z0-9_-]*`)
var oldDeclarationWord = regexp.MustCompile(`(?m)^\s*(?:export\s+)?(?:declare\s+)?(?:async\s+)?(?:type|interface|function|class|namespace|module)\s+(?:[Tt]eams?)\b`)
var oldAssignedFunction = regexp.MustCompile(`^\s*(?:export\s+)?(?:const|let)\s+(?:[Tt]eams?)\s*=\s*(?:async\s+)?(?:function\b|\([^)]*\)\s*=>|[A-Za-z_$][A-Za-z0-9_$]*\s*=>)`)
var typeScriptBlockComment = regexp.MustCompile(`(?s)/\*.*?\*/`)

func TestSourceUsesTemplateAndInstanceVocabulary(t *testing.T) {
	if err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		path = filepath.ToSlash(path)
		if entry.IsDir() {
			switch {
			case path != "." && strings.HasPrefix(entry.Name(), "."), entry.Name() == "node_modules":
				return filepath.SkipDir
			// Hash-pinned writers and the adapter that exposes their original Go names.
			case strings.HasSuffix(path, "/statefile/internal/v017"), path == "internal/staffing/statefile/internal/legacyname":
				return filepath.SkipDir
			}
			return nil
		}
		switch path {
		case "vocabulary_test.go": // The diagnostic and allowlist name the vocabulary they reject.
			return nil
		case "internal/apicontract/api-types.d.ts": // Generated from the published HTTP contract.
			return nil
		}
		switch filepath.Ext(path) {
		case ".go", ".ts", ".tsx":
			source, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if filepath.Ext(path) == ".go" {
				checkGoVocabulary(t, path, source)
			} else {
				checkTypeScriptVocabulary(t, path, source)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func checkGoVocabulary(t *testing.T, path string, source []byte) {
	t.Helper()
	positions := token.NewFileSet()
	file := positions.AddFile(path, -1, len(source))
	var tokens scanner.Scanner
	tokens.Init(file, source, nil, scanner.ScanComments)
	for pos, kind, value := tokens.Scan(); kind != token.EOF; pos, kind, value = tokens.Scan() {
		// The compatibility tests construct values in the fixed writer's Go API.
		if path == "internal/staffing/statefile/legacy_wire_test.go" &&
			kind == token.IDENT && (value == "Definition" || value == "WorkerDefinition") {
			continue
		}
		if kind == token.STRING && allowedGoVocabularyLiteral(path, value) {
			continue
		}
		for _, word := range oldTemplateWord.FindAllString(value, -1) {
			// The architecture checks describe Go type redefinitions, a separate concept.
			if strings.EqualFold(word, "redefinition") || strings.EqualFold(word, "redefinitions") {
				continue
			}
			t.Errorf("%s: replace %q with template vocabulary", file.Position(pos), word)
		}
	}

	tree, err := parser.ParseFile(positions, path, source, parser.SkipObjectResolution)
	if err != nil {
		t.Error(err)
		return
	}
	checkName := func(name *ast.Ident) {
		switch name.Name {
		case "Team", "Teams", "team", "teams":
			t.Errorf("%s: declare %q as a template or instance", positions.Position(name.Pos()), name.Name)
		}
	}
	checkName(tree.Name)
	for _, declaration := range tree.Decls {
		switch d := declaration.(type) {
		case *ast.FuncDecl:
			checkName(d.Name)
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				if named, ok := spec.(*ast.TypeSpec); ok {
					checkName(named.Name)
				}
			}
		}
	}
}

var oldJSONTags = regexp.MustCompile(`json:"(?:definition(?:,omitempty)?|definitions|worker_definitions)"`)
var oldJSONKeys = regexp.MustCompile(`"(?:definition|definitions|worker_definitions)"\s*:`)

func allowedGoVocabularyLiteral(path, value string) bool {
	// The persisted and HTTP JSON fields explicitly keep their established spelling.
	if strings.HasPrefix(value, "`") && oldJSONTags.MatchString(value) {
		return !oldTemplateWord.MatchString(oldJSONTags.ReplaceAllString(value, ""))
	}
	switch path {
	case "internal/words/glossary_test.go":
		// Literal input to the user-facing old-word bans.
		return value == `"team definition"` || value == `"team definitions"` ||
			value == `"Team definition"` || value == `"Team definitions"`
	case "arch_test.go":
		return value == `"definition"` // Forbidden old package path.
	case "tools/check/deadcode.go":
		// The deadcode allowlist names the adapter functions called by the frozen writer.
		return value == `"ParseDefinitionName"` || value == `"ParseTeamName"`
	case "internal/web/hq.go", "internal/web/hq_test.go":
		return value == `"definition"` // HQ launch query and body key.
	case "internal/web/api_editor.go":
		return value == `"duplicate-definition"` // HTTP suggestion operation.
	case "internal/staffing/statefile/legacy_wire_test.go":
		if value == `"definition"` || value == `"worker_definitions"` {
			return true // Explicit assertions about the old JSON keys.
		}
	case "internal/staffing/statefile/store_test.go":
		if value == `"Existing.Definition"` {
			return true // Fixture spelling preserved in older registrations.
		}
	}
	// The compatibility fixtures embed the serialized records themselves.
	return strings.HasPrefix(path, "internal/staffing/statefile/") &&
		strings.HasSuffix(path, "_test.go") && strings.HasPrefix(value, "`") &&
		oldJSONKeys.MatchString(value) && !oldTemplateWord.MatchString(oldJSONKeys.ReplaceAllString(value, ""))
}

// These source files read or construct the established HTTP JSON fields or
// the launch query. The exception is for member access and key syntax only.
var typeScriptWireReaders = map[string]bool{
	"internal/web/src/activity/state.ts":  true,
	"internal/web/src/lib/apply/view.tsx": true,
	"internal/web/src/lib/band-counts.ts": true,
	"internal/web/src/lib/hq/sheets.tsx":  true,
	"internal/web/src/lib/hq/state.ts":    true,
	"internal/web/src/lib/role-check.ts":  true,
	"internal/web/src/templates/state.ts": true,
}

func checkTypeScriptVocabulary(t *testing.T, path string, source []byte) {
	t.Helper()
	comments := typeScriptBlockComment.FindAllIndex(source, -1)
	offset := 0
	for index, line := range strings.Split(string(source), "\n") {
		start := offset
		offset += len(line) + 1
		comment := strings.TrimSpace(line)
		commentLine := strings.HasPrefix(comment, "//") || strings.HasPrefix(comment, "/*") || strings.HasPrefix(comment, "* ")
		if (oldDeclarationWord.MatchString(line) || oldAssignedFunction.MatchString(line)) &&
			!commentLine && !insideVocabularyComment(comments, start) {
			t.Errorf("%s:%d: use a template or instance declaration", path, index+1)
		}
		for _, match := range oldTemplateWord.FindAllStringIndex(line, -1) {
			word := line[match[0]:match[1]]
			before, after := line[:match[0]], line[match[1]:]
			if strings.EqualFold(word, "redefinition") || strings.EqualFold(word, "redefinitions") {
				continue
			}
			if !commentLine && !strings.Contains(before, "//") &&
				!insideVocabularyComment(comments, start+match[0]) && allowedTypeScriptVocabulary(path, word, before, after) {
				continue
			}
			t.Errorf("%s:%d: replace %q with template vocabulary", path, index+1, word)
		}
	}
}

func insideVocabularyComment(comments [][]int, offset int) bool {
	for _, comment := range comments {
		if comment[0] <= offset && offset < comment[1] {
			return true
		}
	}
	return false
}

func allowedTypeScriptVocabulary(path, word, before, after string) bool {
	// The request operation is part of the editor HTTP contract.
	if word == "duplicate-definition" {
		return path == "internal/web/src/templates/state.ts" &&
			strings.HasSuffix(before, "operation: '") && strings.HasPrefix(after, "'")
	}
	if word == "worker_definitions" {
		return path == "e2e/tests/running-state.ts" && strings.HasPrefix(after, ":")
	}
	if word != "definition" && word != "definitions" {
		return false
	}
	// Browser fixtures name the real fields in their HTTP response objects.
	if !typeScriptWireReaders[path] && !strings.HasPrefix(path, "e2e/tests/") {
		return false
	}
	return strings.HasSuffix(before, ".") ||
		strings.HasPrefix(after, ":") || strings.HasPrefix(after, "?:")
}
