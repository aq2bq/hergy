package main

import (
	"go/types"
	"strings"
	"testing"
)

func checkActivityJudgementReferences(t *testing.T, code *architectureCode) {
	t.Helper()
	const owner = internalImportPrefix + "turntaking"
	domain, err := code.imports.Import(owner)
	if err != nil {
		t.Fatal(err)
	}
	allowed := make(map[types.Object]bool)
	for _, name := range []string{
		"ActivityObservation", "ActivityTiming", "ActivityJudgement", "DisplayReading",
		"JudgeActivity", "TeamActivity", "ActivityPane", "HumanResponses",
		"ActivityWorking", "ActivityBlocked", "ActivityStopped", "Stalled", "TeamWorking", "WaitingTurn", "WaitingAnswer",
	} {
		obj := domain.Scope().Lookup(name)
		if obj == nil {
			t.Fatalf("missing activity boundary declaration %s.%s", owner, name)
		}
		allowed[obj] = true
	}
	for typeName, names := range map[string][]string{
		"ActivityObservation": {"Label", "Short", "Sequence", "Working", "Blocked", "Stopped", "SeenAt", "Seen", "Lower", "Crew", "Pane"},
		"ActivityTiming":      {"At", "Elapsed", "Known", "Lower"},
		"ActivityJudgement":   {"State", "Member", "Timing", "HandedOver", "Responses"},
		"ActivityPane":        {"Member", "Agent", "Pane"},
	} {
		typ := domain.Scope().Lookup(typeName).Type()
		for _, name := range names {
			obj, _, _ := types.LookupFieldOrMethod(typ, false, domain, name)
			if obj == nil {
				t.Fatalf("missing activity boundary declaration %s.%s.%s", owner, typeName, name)
			}
			allowed[obj] = true
		}
	}

	adapter, err := code.imports.Import(owner + "/rexadapter")
	if err != nil {
		t.Fatal(err)
	}
	allowed[adapter.Scope().Lookup("ActivityState")] = true

	const activity = internalImportPrefix + "activity"
	for _, pkg := range code.packages {
		if pkg.path != activity && !strings.HasPrefix(pkg.path, activity+"/") {
			continue
		}
		for id, obj := range pkg.info.Uses {
			if obj == nil || obj.Pkg() == nil {
				continue
			}
			path := obj.Pkg().Path()
			if (path == owner || strings.HasPrefix(path, owner+"/")) && !allowed[obj] {
				t.Errorf("%s: Activity cannot read %s to choose a member. Put that decision in internal/turntaking (Turn-taking) and render its ActivityJudgement.",
					code.positions.Position(id.Pos()), obj.Name())
			}
		}
	}
}
