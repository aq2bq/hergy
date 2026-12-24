// Command modelnames lists model identifiers without matching Go declarations.
package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var (
	heading  = regexp.MustCompile(`^## ([0-9]+)\.`)
	modelID  = regexp.MustCompile("`" + `([A-Z][a-z]\w+(?:\.[A-Z]\w+)?)` + "`")
	sections = map[int]string{
		1: "Between contexts", 2: "Staffing", 3: "Recovery", 4: "Turn-taking", 12: "Settings",
	}
)

func main() {
	root := flag.String("root", ".", "checkout to scan")
	review := flag.Bool("review", false, "reproduce the review's production-only spelling scan")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "Usage: modelnames [-root checkout] [-review] model.md")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	if err := report(*root, flag.Arg(0), *review); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func report(root, model string, review bool) error {
	doc, err := os.ReadFile(model)
	if err != nil {
		return err
	}

	names := map[string]bool{}
	if err := scanCheckout(root, review, names); err != nil {
		return err
	}

	seen := map[string]bool{}
	var section string
	var missing []string
	for line := range strings.SplitSeq(string(doc), "\n") {
		if match := heading.FindStringSubmatch(line); match != nil {
			number, _ := strconv.Atoi(match[1])
			section = sections[number]
		}
		if section == "" {
			continue
		}
		for _, match := range modelID.FindAllStringSubmatch(line, -1) {
			name := match[1]
			if seen[name] {
				continue
			}
			seen[name] = true
			lookup := name
			if review {
				if _, last, found := strings.Cut(name, "."); found {
					lookup = last
				}
			}
			if !names[lookup] {
				missing = append(missing, section+"\t"+name)
			}
		}
	}
	for _, row := range missing {
		fmt.Fprintln(os.Stdout, row)
	}
	fmt.Fprintf(os.Stderr, "%d of %d model names missing\n", len(missing), len(seen))
	return nil
}

func scanCheckout(root string, review bool, names map[string]bool) error {
	fileSet := token.NewFileSet()
	return filepath.WalkDir(filepath.Join(root, "internal"), func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && (entry.Name() == "v017" || entry.Name() == "testdata") {
			return filepath.SkipDir
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		if review {
			if strings.HasSuffix(path, "_test.go") {
				return nil
			}
			return scanReviewNames(path, names)
		}
		return scanDeclarations(fileSet, path, names)
	})
}

func scanDeclarations(fileSet *token.FileSet, path string, names map[string]bool) error {
	file, err := parser.ParseFile(fileSet, path, nil, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	testFile := strings.HasSuffix(path, "_test.go")
	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			if testFile && (decl.Recv != nil || !strings.HasPrefix(decl.Name.Name, "Test")) {
				continue
			}
			names[decl.Name.Name] = true
			if decl.Recv != nil {
				if id := receiverName(decl.Recv.List[0].Type); id != "" {
					names[id+"."+decl.Name.Name] = true
				}
			}
		case *ast.GenDecl:
			if testFile {
				continue
			}
			for _, spec := range decl.Specs {
				switch spec := spec.(type) {
				case *ast.TypeSpec:
					recordTypeNames(spec, names)
				case *ast.ValueSpec:
					for _, name := range spec.Names {
						names[name.Name] = true
					}
				}
			}
		}
	}
	return nil
}

func receiverName(receiver ast.Expr) string {
	switch receiver := receiver.(type) {
	case *ast.Ident:
		return receiver.Name
	case *ast.StarExpr:
		return receiverName(receiver.X)
	case *ast.IndexExpr:
		return receiverName(receiver.X)
	case *ast.IndexListExpr:
		return receiverName(receiver.X)
	default:
		return ""
	}
}

func recordTypeNames(spec *ast.TypeSpec, names map[string]bool) {
	names[spec.Name.Name] = true
	var fields *ast.FieldList
	switch shape := spec.Type.(type) {
	case *ast.StructType:
		fields = shape.Fields
	case *ast.InterfaceType:
		fields = shape.Methods
	default:
		return
	}
	for _, field := range fields.List {
		for _, name := range field.Names {
			names[spec.Name.Name+"."+name.Name] = true
		}
	}
}

// These patterns reproduce the original review's text scan, including its
// treatment of constants written within a group and of qualified names.
var reviewDecls = []*regexp.Regexp{
	regexp.MustCompile(`(?m)^type (\w+)\b([^\n]*)`),
	regexp.MustCompile(`(?m)^func (?:\(\w+ \*?\w+\) )?(\w+)\(`),
	regexp.MustCompile(`(?m)^\t([A-Z]\w+)\s+(?:[A-Z]\w+\s+)?=\s*(?:iota|")`),
	regexp.MustCompile(`(?m)^\t([A-Z]\w+)\s*(?://.*)?$`),
}

var (
	typeGroup = regexp.MustCompile(`(?ms)^type \(\n(.*?)^\)`)
	groupType = regexp.MustCompile(`(?m)^\t(\w+) `)
)

func scanReviewNames(path string, names map[string]bool) error {
	src, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	for _, pattern := range reviewDecls {
		for _, match := range pattern.FindAllSubmatch(src, -1) {
			if len(match) > 2 && strings.HasPrefix(strings.TrimSpace(string(match[2])), "=") {
				continue
			}
			names[string(match[1])] = true
		}
	}
	for _, block := range typeGroup.FindAllSubmatch(src, -1) {
		for _, match := range groupType.FindAllSubmatch(block[1], -1) {
			names[string(match[1])] = true
		}
	}
	return nil
}
