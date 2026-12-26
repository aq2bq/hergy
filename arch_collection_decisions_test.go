package main

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"
	"testing"
)

type collectionCall struct {
	position token.Pos
	caller   string
	rule     string
}

func checkCollectionDecisions(t *testing.T, positions *token.FileSet, pkg architecturePackage, file *ast.File, observations map[observationType][]string) {
	t.Helper()
	for _, call := range collectionCalls(pkg, file, observations) {
		if _, allowed := collectionReadings[call.caller+" -> "+call.rule]; allowed {
			continue
		}
		t.Errorf("%s: %s applies %s one item at a time. Have the owning domain value (such as Down, Record, Team, or Launch) return the selected and ordered collection in a plan or reading. Iterate over that answer to read, act, or render.",
			positions.Position(call.position), call.caller, call.rule)
	}
}

// These callers use a plan or judgement already made by the domain or ask
// whether the next I/O step can run after an observation or write.
var collectionReadings = map[string]string{
	"internal/activity.Of -> internal/turntaking.ActivityJudgement.HandedOver":                       "Paints an existing judgement on each figure node.",
	"internal/recovery/rexadapter.ObserveLive -> internal/recovery.Observation.ExpectLivePane":       "Requests the next Rex reading for an offered agent.",
	"internal/recovery/rexadapter.ObserveLive -> internal/staffing.Agent.MatchesRecoveryStart":       "Checks that the start data exists before the conversation read.",
	"internal/recovery/rexadapter.ObserveLive -> internal/recovery.Observation.ReadLiveConversation": "Checks the result of the preceding conversation read.",
	"internal/staffing/rexadapter/launcher.waitDownPanes -> internal/staffing.LaunchDown.TimedOut":   "Stops polling the closed panes at the deadline.",
	"internal/app.planInstance -> internal/staffing.Plan.HasLegacyReceipt":                           "Renders a warning already computed by the member plan.",
	"internal/app.planInstance -> internal/staffing.Plan.Changed":                                    "Renders the member's existing apply plan.",
	"internal/app.resumeOverrides -> internal/staffing.ConversationSelection.ConflictsWith":          "Checks an already selected conversation before opening a pane.",
	"internal/app.restart -> internal/recovery.Record.ObservationFailed":                             "Saves the attempt after the pane read failed.",
	"internal/app.restart -> internal/recovery.Record.MayClaim":                                      "Claims an offered candidate after reading its pane.",
	"internal/app.observeTurnExits -> internal/turntaking.Instance.ObserveExit":                      "Records each witnessed signal and tracks whether persistence is needed.",
	"internal/app.settleTurnExits -> internal/turntaking.Instance.SettleExit":                        "Applies each resolved exit and tracks whether persistence is needed.",
}

func collectionCalls(pkg architecturePackage, file *ast.File, observations map[observationType][]string) []collectionCall {
	if !collectionBoundary(pkg.path) {
		return nil
	}
	callbacks := namedCollectionCallbacks(pkg.info, file)
	var calls []collectionCall
	ast.PreorderStack(file, nil, func(node ast.Node, parents []ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		fn := collectionFunction(pkg.info, call.Fun)
		if fn == nil || fn.Pkg() == nil {
			return true
		}
		owner, usedForChoice := collectionContext(pkg.info, callbacks, parents, call)
		if owner == "" || !collectionDecision(fn, usedForChoice, observations) {
			return true
		}
		caller := strings.TrimPrefix(pkg.path, modulePath+"/") + "." + owner
		calls = append(calls, collectionCall{position: call.Pos(), caller: caller, rule: qualifiedDomainFunction(fn)})
		return true
	})
	return calls
}

func collectionBoundary(path string) bool {
	short, ok := strings.CutPrefix(path, internalImportPrefix)
	if !ok {
		return false
	}
	root, child, _ := strings.Cut(short, "/")
	switch root {
	case "activity", "app", "cli", "display", "statefile", "web":
		return true
	}
	adapter, _, _ := strings.Cut(child, "/")
	return adapter == "rexadapter" || adapter == "statefile"
}

func collectionFunction(info types.Info, expression ast.Expr) *types.Func {
	fn, _ := collectionObject(info, expression).(*types.Func)
	return fn
}

func collectionObject(info types.Info, expression ast.Expr) types.Object {
	switch expr := ast.Unparen(expression).(type) {
	case *ast.SelectorExpr:
		return info.ObjectOf(expr.Sel)
	case *ast.Ident:
		return info.ObjectOf(expr)
	case *ast.IndexExpr:
		return collectionObject(info, expr.X)
	case *ast.IndexListExpr:
		return collectionObject(info, expr.X)
	default:
		return nil
	}
}

func isCollectionOperation(fn *types.Func) bool {
	if fn == nil || fn.Pkg() == nil {
		return false
	}
	return fn.Pkg().Path() == "slices" ||
		(fn.Pkg().Path() == "sort" && (fn.Name() == "Slice" || fn.Name() == "SliceStable"))
}

func namedCollectionCallbacks(info types.Info, file *ast.File) map[types.Object]bool {
	callbacks := make(map[types.Object]bool)
	for node := range ast.Preorder(file) {
		call, ok := node.(*ast.CallExpr)
		if !ok || !isCollectionOperation(collectionFunction(info, call.Fun)) {
			continue
		}
		for _, arg := range call.Args {
			obj := collectionObject(info, arg)
			if obj != nil {
				if _, callable := obj.Type().Underlying().(*types.Signature); callable {
					callbacks[obj] = true
				}
			}
		}
	}
	return callbacks
}

// Scalar decisions also count when assigned to a local or passed onward. For
// other observation results, look for a condition or a collection callback.
func collectionContext(info types.Info, callbacks map[types.Object]bool, parents []ast.Node, child ast.Node) (owner string, choice bool) {
	inCollection := false
	for _, parent := range slices.Backward(parents) {
		switch parent := parent.(type) {
		case *ast.FuncDecl:
			if callbacks[info.Defs[parent.Name]] {
				return parent.Name.Name, true
			}
			if inCollection {
				return parent.Name.Name, choice
			}
			return "", false
		case *ast.ForStmt:
			inCollection = inCollection || parent.Init != child
			choice = choice || parent.Cond == child
		case *ast.RangeStmt:
			inCollection = inCollection || parent.Body == child
		case *ast.IfStmt:
			choice = choice || parent.Cond == child
		case *ast.CaseClause:
			_, body := child.(ast.Stmt)
			choice = choice || !body
		case *ast.SwitchStmt:
			choice = choice || parent.Tag == child
		case *ast.CallExpr:
			if _, closure := child.(*ast.FuncLit); closure && isCollectionOperation(collectionFunction(info, parent.Fun)) {
				inCollection, choice = true, true
			}
		case *ast.AssignStmt:
			if _, closure := child.(*ast.FuncLit); closure && len(parent.Lhs) == 1 && len(parent.Rhs) == 1 &&
				parent.Rhs[0] == child && callbacks[collectionObject(info, parent.Lhs[0])] {
				inCollection, choice = true, true
			}
		case *ast.ValueSpec:
			if _, closure := child.(*ast.FuncLit); closure && len(parent.Names) == 1 && len(parent.Values) == 1 &&
				parent.Values[0] == child && callbacks[info.ObjectOf(parent.Names[0])] {
				inCollection, choice = true, true
			}
		}
		child = parent
	}
	return "", false
}

func collectionDecision(fn *types.Func, choice bool, observations map[observationType][]string) bool {
	sig := fn.Signature()
	if sig.Results().Len() != 1 {
		return false
	}
	if observationDomain(fn.Pkg().Path()) {
		result, _ := sig.Results().At(0).Type().Underlying().(*types.Basic)
		if result != nil && (result.Kind() == types.Bool || result.Kind() == types.Int) {
			return true
		}
	}
	if !choice || sig.Recv() == nil {
		return false
	}
	receiver := collectionReceiver(sig)
	if receiver == nil {
		return false
	}
	key := observationType{fn.Pkg().Path(), receiver.Obj().Name()}
	return len(observations[key]) != 0 || key == (observationType{internalImportPrefix + "turntaking", "ActivityState"})
}

func collectionReceiver(sig *types.Signature) *types.Named {
	if sig.Recv() == nil {
		return nil
	}
	typ := types.Unalias(sig.Recv().Type())
	if ptr, ok := typ.(*types.Pointer); ok {
		typ = types.Unalias(ptr.Elem())
	}
	named, _ := typ.(*types.Named)
	return named
}

func qualifiedDomainFunction(fn *types.Func) string {
	packageName := strings.TrimPrefix(fn.Pkg().Path(), modulePath+"/")
	if recv := collectionReceiver(fn.Signature()); recv != nil {
		return packageName + "." + recv.Obj().Name() + "." + fn.Name()
	}
	return packageName + "." + fn.Name()
}
