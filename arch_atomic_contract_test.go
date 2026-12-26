package main

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

type atomicWriteCase struct {
	name             string
	caller           string // direct caller of the shared Write, empty for the note writer
	path             string
	prefix           string
	readsBeforeWrite bool // a directory at the destination fails during the existing state read
	keepsTemp        bool // the v0.17 note writer retains a temp file after a failed rename
	write            func() error
}

// These paths and prefixes are from v0.17.0 (2d43673e). An actual failed
// rename captures the source name after the writer has finished creating it.
func TestStateWritersKeepV017PathsAndTempNames(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_STATE_HOME", root)
	dir := filepath.Join(root, "hergy")
	team, err := name.ParseInstanceName("demo")
	if err != nil {
		t.Fatal(err)
	}
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	cases := []atomicWriteCase{{
		name: "registration", caller: "staffing/statefile.Store.write",
		path: filepath.Join(dir, "teams", "demo.json"), prefix: ".team-",
		write: func() error {
			_, err := store.Begin(team, staffingfile.LaunchInputs{Workspace: staffingfile.Workspace{
				ID: "session:01a27827-3a32-7de2-8311-7bab3356b0bd",
			}})
			return err
		},
	}}
	cases = append(cases, relationAtomicWrite(t, dir))
	cases = append(cases, turnAtomicWrites(dir)...)
	cases = append(cases, recoveryAtomicWrites(dir)...)

	want := map[string]int{}
	for _, c := range cases {
		if c.caller != "" {
			want[c.caller] = 1
		}
		t.Run(c.name, func(t *testing.T) { checkAtomicWrite(t, c) })
	}
	if got := sharedWriteCallers(t); !maps.Equal(got, want) {
		t.Fatalf("calls to statefile.Write = %v, test table covers %v", got, want)
	}
}

func relationAtomicWrite(t *testing.T, dir string) atomicWriteCase {
	t.Helper()
	store := staffingfile.At(filepath.Join(dir, "teams"))
	project, err := place.NewProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	template, err := name.ParseTemplateName("review")
	if err != nil {
		t.Fatal(err)
	}
	register := func(raw string) staffing.Run {
		team, err := name.ParseInstanceName(raw)
		if err != nil {
			t.Fatal(err)
		}
		gen, err := store.Begin(team, staffingfile.LaunchInputs{Template: template, Project: project, TeamYAML: project,
			Workspace: staffingfile.Workspace{ID: "session:01a27827-3a32-7de2-8311-7bab3356b0bd"}})
		if err != nil {
			t.Fatal(err)
		}
		return staffing.Run{Instance: raw, Launch: gen}
	}
	link := staffing.Relation{Kind: staffing.Pair, A: register("studio"), B: register("audit")}
	return atomicWriteCase{
		name: "relations", caller: "staffing/statefile.Store.writeRelations",
		path: filepath.Join(dir, "relations.json"), readsBeforeWrite: true,
		write: func() error { return store.Link(link) },
	}
}

func checkAtomicWrite(t *testing.T, c atomicWriteCase) {
	t.Helper()
	if err := c.write(); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(c.path); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("final path %q: info=%v err=%v", c.path, info, err)
	}
	if err := os.Remove(c.path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(c.path, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Remove(c.path); err != nil {
			t.Error(err)
		}
	})

	if c.readsBeforeWrite {
		var fail *os.PathError
		if err := c.write(); !errors.As(err, &fail) || fail.Op != "read" || fail.Path != c.path {
			t.Fatalf("expected a failed read of %q, got %v", c.path, err)
		}
		return
	}

	var fail *os.LinkError
	if err := c.write(); !errors.As(err, &fail) || fail.Op != "rename" || fail.New != c.path {
		t.Fatalf("expected a rename to %q, got %v", c.path, err)
	}
	suffix, ok := strings.CutPrefix(filepath.Base(fail.Old), c.prefix)
	if _, err := strconv.ParseUint(suffix, 10, 64); filepath.Dir(fail.Old) != filepath.Dir(c.path) || !ok || err != nil {
		t.Fatalf("temp path %q does not match %q", fail.Old, filepath.Join(filepath.Dir(c.path), c.prefix+"*"))
	}
	_, err := os.Stat(fail.Old)
	if c.keepsTemp && err != nil || !c.keepsTemp && !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("temp after failed rename %q: keepsTemp=%t, stat=%v", fail.Old, c.keepsTemp, err)
	}
}

// Derive direct call sites from Go imports and calls so a new writer needs a
// row in the integration test, including when the import is aliased.
func sharedWriteCallers(t *testing.T) map[string]int {
	t.Helper()
	got := make(map[string]int)
	root, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", ".local", ".bin", "testdata", "vendor":
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		alias := statefileImportName(file)
		if alias != "" {
			pkg, err := filepath.Rel(filepath.Join(root, "internal"), filepath.Dir(path))
			if err != nil {
				return err
			}
			countSharedWrites(got, filepath.ToSlash(pkg), file, alias)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func statefileImportName(file *ast.File) string {
	for _, imp := range file.Imports {
		path, _ := strconv.Unquote(imp.Path.Value)
		if path == "github.com/aq2bq/hergy/internal/statefile" {
			if imp.Name == nil {
				return "statefile"
			}
			return imp.Name.Name
		}
	}
	return ""
}

func countSharedWrites(got map[string]int, pkg string, file *ast.File, alias string) {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		caller := pkg + "." + fn.Name.Name
		if fn.Recv != nil {
			receiver := fn.Recv.List[0].Type
			if pointer, ok := receiver.(*ast.StarExpr); ok {
				receiver = pointer.X
			}
			if named, ok := receiver.(*ast.Ident); ok {
				caller = pkg + "." + named.Name + "." + fn.Name.Name
			}
		}
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			if call, ok := node.(*ast.CallExpr); ok {
				if selector, ok := call.Fun.(*ast.SelectorExpr); ok && selector.Sel.Name == "Write" {
					if qualifier, ok := selector.X.(*ast.Ident); ok && qualifier.Name == alias {
						got[caller]++
					}
				}
			}
			return true
		})
	}
}
