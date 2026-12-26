package main

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The file-specific rules read source directly. The layer check uses the Go
// package graph, including tests. go run ./tools/check runs both as the "arch"
// gate.

const modulePath = "github.com/aq2bq/hergy"

// importsOf maps each non-test Go file to the module packages it imports, as
// package names under internal/ ("cli", "i18n", …); main.go is "main".
func importsOf(t *testing.T) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	walk := func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() != "." && strings.HasPrefix(d.Name(), ".") {
			return fs.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		var imports []string
		for _, imp := range f.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return err
			}
			switch {
			case p == modulePath:
				imports = append(imports, "main")
			case strings.HasPrefix(p, modulePath+"/internal/"):
				imports = append(imports, strings.TrimPrefix(p, modulePath+"/internal/"))
			case strings.HasPrefix(p, modulePath+"/"):
				imports = append(imports, strings.TrimPrefix(p, modulePath+"/"))
			}
		}
		sort.Strings(imports)
		out[filepath.ToSlash(file)] = imports
		return nil
	}
	if err := filepath.WalkDir("internal", walk); err != nil {
		t.Fatal(err)
	}
	if err := walk("main.go", fakeEntry{}, nil); err != nil {
		t.Fatal(err)
	}
	return out
}

type fakeEntry struct{ fs.DirEntry }

func (fakeEntry) IsDir() bool { return false }

// packageOf is the package a file under internal/ belongs to, as the path under
// internal/ writes it: a package nested under another (internal/web/rulesview)
// is told apart from its parent, because it is a package of its own.
func packageOf(file string) string {
	if file == "main.go" {
		return "main"
	}
	return strings.TrimPrefix(filepath.ToSlash(filepath.Dir(file)), "internal/")
}

func TestImportDirection(t *testing.T) {
	imports := importsOf(t)
	files := make([]string, 0, len(imports))
	for f := range imports {
		files = append(files, f)
	}
	sort.Strings(files)

	t.Run("app does not import boundary packages", func(t *testing.T) {
		for _, f := range files {
			if packageOf(f) == "app" || strings.HasPrefix(packageOf(f), "app/") {
				for _, imp := range imports[f] {
					if imp == "cli" || imp == "web" {
						t.Errorf("%s: app must not import %s", f, imp)
					}
				}
			}
		}
	})

	t.Run("settings has canonical packages", func(t *testing.T) {
		retired := []string{
			"catalog", "check", "definition", "effect", "migrate", "profile", "rules", "app/model",
			"app/internal/catalog", "app/internal/check", "app/internal/effect", "app/internal/name",
			"app/internal/newtemplate", "app/internal/place", "app/internal/prompt",
			"app/internal/migrate", "app/internal/resourcewrite",
		}
		for _, file := range files {
			for _, pkg := range append([]string{packageOf(file)}, imports[file]...) {
				for _, old := range retired {
					if pkg == old || strings.HasPrefix(pkg, old+"/") {
						t.Errorf("%s uses retired package internal/%s", file, pkg)
					}
				}
			}
			if strings.HasPrefix(file, "internal/app/resources") &&
				file != "internal/app/resources_prompt.go" && file != "internal/app/resources_topology.go" {
				t.Errorf("%s: configuration resource operations belong in internal/settings/resource", file)
			}
		}
	})

	t.Run("settings decisions do not depend on runtime contexts", func(t *testing.T) {
		runtime := []string{"main", "app", "cli", "web", "display", "staffing", "recovery", "turntaking", "agentcli", "rexclient"}
		for _, file := range files {
			pkg := packageOf(file)
			if pkg != "settings" && !strings.HasPrefix(pkg, "settings/") {
				continue
			}
			for _, imp := range imports[file] {
				root, _, _ := strings.Cut(imp, "/")
				if slices.Contains(runtime, root) {
					t.Errorf("%s: settings must not import internal/%s", file, imp)
				}
			}
		}
	})

	t.Run("web uses the display types directly", checkDisplayTypeOwners)

	t.Run("app and web use settings entry points", func(t *testing.T) {
		yaml := []string{"settings/templateyaml", "settings/profileyaml", "settings/ruleyaml"}
		for _, file := range files {
			root, _, _ := strings.Cut(packageOf(file), "/")
			if root != "app" && root != "web" {
				continue
			}
			for _, imp := range imports[file] {
				// The running topology combines Staffing's registered edit with the current YAML.
				if file == "internal/app/resources_topology.go" && imp == "settings/templateyaml" {
					continue
				}
				if slices.Contains(yaml, imp) {
					t.Errorf("%s: use a settings entry point in place of internal/%s", file, imp)
				}
			}
		}
	})

	t.Run("only main imports cli", func(t *testing.T) {
		for _, f := range files {
			if packageOf(f) != "main" && slices.Contains(imports[f], "cli") {
				t.Errorf("%s: only main.go may import internal/cli", f)
			}
		}
	})

	t.Run("package layers follow the import graph", checkLayerImports)
	t.Run("registered driver names stay in agentcli", checkDriverKindLiterals)
	var code *architectureCode
	typedCode := func(t *testing.T) *architectureCode {
		if code == nil {
			code = readArchitectureCode(t)
		}
		return code
	}
	t.Run("observation branches stay with their owners", func(t *testing.T) {
		checkObservationBranches(t, typedCode(t))
	})
	t.Run("Rex Lua keeps only the prompt's status rechecks", func(t *testing.T) {
		checkRexLuaObservations(t, typedCode(t))
	})
	t.Run("activity and display render the Turn-taking judgement", func(t *testing.T) {
		checkActivityJudgementReferences(t, typedCode(t))
	})

	t.Run("recovery replacement entry points have restricted callers", func(t *testing.T) {
		checkRecoveryReplacementReferences(t, typedCode(t))
	})

	t.Run("domain functions are used in production", func(t *testing.T) {
		checkDomainFunctions(t, typedCode(t))
	})
	t.Run("domain decisions take domain inputs", func(t *testing.T) {
		checkScalarDomainEntries(t, typedCode(t))
	})

	t.Run("the rules name real packages", func(t *testing.T) {
		seen := map[string]bool{}
		for _, f := range files {
			seen[packageOf(f)] = true
		}
		for _, pkg := range []string{"cli", "app", "web"} {
			if !seen[pkg] {
				t.Errorf("internal/%s is in the rules but has no Go file", pkg)
			}
		}
	})
}
