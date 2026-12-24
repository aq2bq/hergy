package main

import (
	"go/ast"
	"go/types"
	"strings"
	"testing"
)

const referenceDirective = "//hergy:reference "

// Compare the resolved declarations so renaming an import, taking a function
// value, or using a promoted method does not hide the reference.
func checkRecoveryReplacementReferences(t *testing.T, code *architectureCode) {
	t.Helper()
	owners := make(map[*types.Func]string)
	for _, pkg := range code.packages {
		for _, file := range pkg.files {
			for node := range ast.Preorder(file) {
				switch n := node.(type) {
				case *ast.FuncDecl:
					recordReferenceOwner(n.Name, n.Doc, pkg.info, owners)
				case *ast.InterfaceType:
					for _, method := range n.Methods.List {
						for _, name := range method.Names {
							recordReferenceOwner(name, method.Doc, pkg.info, owners)
						}
					}
				}
			}
		}
	}
	if len(owners) == 0 {
		t.Fatal("no checked recovery replacement entry points")
	}

	for _, pkg := range code.packages {
		for ident, obj := range pkg.info.Uses {
			fn, ok := obj.(*types.Func)
			if !ok {
				continue
			}
			if owner, restricted := owners[fn.Origin()]; restricted && pkg.path != owner {
				t.Errorf("%s: %s may only reference %s from %s. Put replacement conditions in internal/recovery's Record.ApproveReplacement and ReplacementApproval.ConfirmPane",
					code.positions.Position(ident.Pos()), pkg.path, fn.Name(), owner)
			}
		}
	}
}

func recordReferenceOwner(ident *ast.Ident, doc *ast.CommentGroup, info types.Info, owners map[*types.Func]string) {
	if doc == nil {
		return
	}
	for _, line := range doc.List {
		owner, marked := strings.CutPrefix(line.Text, referenceDirective)
		if marked {
			fn := info.Defs[ident].(*types.Func)
			owners[fn.Origin()] = modulePath + "/" + owner
		}
	}
}
