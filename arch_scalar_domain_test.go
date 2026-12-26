package main

import (
	"go/ast"
	"go/types"
	"testing"
)

func checkScalarDomainEntries(t *testing.T, code *architectureCode) {
	t.Helper()
	for _, pkg := range code.packages {
		if !observationDomain(pkg.path) {
			continue
		}
		for _, file := range pkg.files {
			for _, fn := range scalarDomainEntries(pkg, file) {
				name := qualifiedDomainFunction(fn)
				if _, allowed := scalarEntryReasons[name]; allowed {
					continue
				}
				t.Errorf("%s: %s takes only basic or time values. Put the rule on its domain value and return a plan or reading that selects and orders the result.",
					code.positions.Position(fn.Pos()), name)
			}
		}
	}
}

// Retain the existing standalone conversions, syntax checks and policies.
// New decisions should take the domain data they need instead of recreating
// the decision one scalar input at a time at the call site.
var scalarEntryReasons = map[string]string{
	"internal/settings.ReadDescription":           "Decodes text entering Settings.",
	"internal/settings.TemplateProblem":           "Describes an individual template-syntax problem.",
	"internal/settings.DuplicateRoleName":         "Suggests the initial editable draft name.",
	"internal/settings.AllowsLedgerWrite":         "Checks the literal ledger entry name.",
	"internal/settings.ValidAgentKind":            "Validates agent-kind spelling.",
	"internal/settings.ValidEnvName":              "Validates environment-name spelling.",
	"internal/settings.ValidArgument":             "Validates individual profile arguments.",
	"internal/settings.MissingPromptTemplatePart": "Recognises missing placeholders in template syntax.",
	"internal/staffing.WorkerTabClose":            "Decides the existing separate tab close effect after pane selection.",
	"internal/staffing.StartupTimeout":            "Normalizes the startup timeout option.",
	"internal/staffing.AllowsStartupTimeout":      "Validates the startup timeout option.",
	"internal/recovery.TerminalQuiet":             "Compares timestamps for the existing terminal idle observation.",
	"internal/turntaking.NamesOutside":            "Recognises spellings for the outside participant.",
}

func scalarDomainEntries(pkg architecturePackage, file *ast.File) []*types.Func {
	var functions []*types.Func
	for _, node := range file.Decls {
		decl, ok := node.(*ast.FuncDecl)
		if !ok || decl.Recv != nil || !decl.Name.IsExported() {
			continue
		}
		fn := pkg.info.Defs[decl.Name].(*types.Func)
		params := fn.Signature().Params()
		if params.Len() == 0 || !onlyBasicOrTime(params) || constructsTemplateEdit(fn) {
			continue
		}
		functions = append(functions, fn)
	}
	return functions
}

func onlyBasicOrTime(params *types.Tuple) bool {
	for param := range params.Variables() {
		switch typ := types.Unalias(param.Type()).(type) {
		case *types.Basic:
		case *types.Named:
			obj := typ.Obj()
			if obj.Pkg() == nil || obj.Pkg().Path() != "time" || (obj.Name() != "Time" && obj.Name() != "Duration") {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func constructsTemplateEdit(fn *types.Func) bool {
	result := fn.Signature().Results()
	if fn.Pkg().Path() != internalImportPrefix+"settings" || result.Len() != 1 {
		return false
	}
	named, ok := types.Unalias(result.At(0).Type()).(*types.Named)
	return ok && named.Obj().Pkg() == fn.Pkg() && named.Obj().Name() == "TemplateEdit"
}
