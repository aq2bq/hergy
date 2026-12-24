package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/agentcli"
)

func checkDriverKindLiterals(t *testing.T) {
	t.Helper()
	names := make(map[string]bool)
	for _, kind := range agentcli.KindChoices() {
		names[kind.Name] = true
	}

	positions := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		file := filepath.ToSlash(path)
		if entry.IsDir() {
			switch {
			case file == "internal/agentcli":
				return fs.SkipDir
			case path != "." && strings.HasPrefix(entry.Name(), "."):
				return fs.SkipDir
			case entry.Name() == "testdata", entry.Name() == "vendor", entry.Name() == "node_modules":
				return fs.SkipDir
			default:
				return nil
			}
		}
		if !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") {
			return nil
		}
		tree, err := parser.ParseFile(positions, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		defaultKind := scaffoldDefaultKind(file, tree)
		for node := range ast.Preorder(tree) {
			lit, ok := node.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING || lit == defaultKind {
				continue
			}
			value, err := strconv.Unquote(lit.Value)
			if err != nil {
				return err
			}
			if names[value] {
				t.Errorf("%s: registered agent kind %q. %s", positions.Position(lit.Pos()), value, kindOwnership)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	checkWebDriverKindLiterals(t, names)
}

const kindOwnership = "種類ごとの事実は agentcli の Driver に置き、画面には KindChoices で渡す"

// Match comments and quoted tokens as units so a quote in either cannot start
// a second match. The three alternatives cover quoted keys and literal values.
var webKindTokens = regexp.MustCompile(`//[^\r\n]*|/\*[\s\S]*?\*/|"(?:[^"\\\r\n]|\\[\s\S])*"|'(?:[^'\\\r\n]|\\[\s\S])*'|\x60(?:[^\x60\\]|\\[\s\S])*\x60`)

// Scan complete source tokens, including JSX text and comments. A hyphenated
// identifier such as a profile name is a single token.
var webKindWords = regexp.MustCompile(`[\pL\pN_$-]+`)

func checkWebDriverKindLiterals(t *testing.T, names map[string]bool) {
	t.Helper()
	err := filepath.WalkDir("internal/web/src", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == "testdata" || entry.Name() == "__tests__" {
				return fs.SkipDir
			}
			return nil
		}
		ext := filepath.Ext(path)
		stem := strings.TrimSuffix(entry.Name(), ext)
		if ext != ".ts" && ext != ".tsx" || strings.HasSuffix(stem, ".typecheck") ||
			strings.HasSuffix(stem, ".test") || strings.HasSuffix(stem, ".spec") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		report := func(start int, value string) {
			t.Errorf("%s:%d: registered agent kind %q. %s", filepath.ToSlash(path), bytes.Count(src[:start], []byte("\n"))+1, value, kindOwnership)
		}
		for _, span := range webKindWords.FindAllIndex(src, -1) {
			value := string(src[span[0]:span[1]])
			if names[strings.ToLower(value)] {
				report(span[0], value)
			}
		}
		// The raw scan cannot see a kind spelled with an escape inside a literal.
		for _, span := range webKindTokens.FindAllIndex(src, -1) {
			start, end := span[0], span[1]
			if src[start] == '/' {
				continue
			}
			value := string(src[start+1 : end-1])
			if raw, err := strconv.Unquote("\"" + value + "\""); err == nil && raw != value && names[strings.ToLower(raw)] {
				report(start, raw)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The bundled scaffold names the kind in its initial profile.
func scaffoldDefaultKind(path string, file *ast.File) ast.Expr {
	if path != "internal/scaffold/scaffold.go" {
		return nil
	}
	for node := range ast.Preorder(file) {
		value, ok := node.(*ast.ValueSpec)
		if ok && len(value.Names) == 1 && value.Names[0].Name == "ProfileKind" && len(value.Values) == 1 {
			return value.Values[0]
		}
	}
	return nil
}
