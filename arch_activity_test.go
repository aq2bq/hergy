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
		"ActivityCards", "ActivityCard", "ActivityOrder",
		"JudgeActivity", "InstanceActivity", "ActivityPane", "HumanResponses",
		"HumanResponse", "HumanQuestion", "ActivityStall", "PermissionQuestion", "TurnQuestion",
		"Meaning", "OutsideReason", "OutsideHolding", "AskedMemberHolding", "MemberHolding", "TeamHolding",
		"Silent", "Nobody", "Unclear", "Unanswered", "DeliveryUndelivered", "RecipientExited", "EndUnconfirmed",
		"Readiness", "Working", "WaitingForPermission", "Idle", "Done", "Unknown", "ScreenReading",
		"StatusReading", "StatusLine", "StatusRecovery", "StatusSession",
		"StatusReported", "StatusAbsent", "StatusUnchanged", "StatusPermission",
		"ActivityWorking", "ActivityBlocked", "ActivityStopped", "Stalled", "TeamWorking", "WaitingTurn", "WaitingAnswer", "WaitingForTeam",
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
		"ActivityCards":       {"Order"},
		"ActivityOrder":       {"Index", "BoardRank"},
		"ActivityCard":        {"Name", "State", "Elapsed"},
		"ActivityJudgement":   {"State", "Member", "Timing", "HandedOver", "Responses", "Team"},
		"ActivityPane":        {"Member", "Agent", "Pane"},
		"HumanResponses":      {"Waiting", "Primary", "Stall", "WaitingFor"},
		"HumanResponse":       {"ActivityPane", "Question"},
		"ActivityStall":       {"Latest"},
		"DisplayReading":      {"Holder", "From", "Why", "Meaning"},
		"Meaning":             {"Holder", "From", "FromHuman", "Waits"},
		"OutsideHolding":      {"Why"},
		"AskedMemberHolding":  {"Name"},
		"MemberHolding":       {"Name"},
		"TeamHolding":         {"Address"},
		"ScreenReading":       {"Hash", "At"},
		"StatusReading":       {"Rows", "MovedSession"},
		"StatusLine":          {"Name", "Report", "Mark", "Live", "Worker", "UnchangedMinutes", "Recovery", "Session"},
		"StatusRecovery":      {"Phase", "Disposition", "Conversation"},
		"StatusSession":       {"ID", "Label", "Window", "ReturnTo"},
	} {
		typ := domain.Scope().Lookup(typeName).Type()
		for _, name := range names {
			obj, _, _ := types.LookupFieldOrMethod(typ, true, domain, name)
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
	for _, name := range []string{"ActivityState"} {
		obj := adapter.Scope().Lookup(name)
		if obj == nil {
			t.Fatalf("missing activity boundary declaration %s.%s", adapter.Path(), name)
		}
		allowed[obj] = true
	}

	const activity = internalImportPrefix + "activity"
	const display = internalImportPrefix + "display"
	for _, pkg := range code.packages {
		inActivity := pkg.path == activity || strings.HasPrefix(pkg.path, activity+"/")
		inDisplay := pkg.path == display || strings.HasPrefix(pkg.path, display+"/")
		if !inActivity && !inDisplay {
			continue
		}
		for id, obj := range pkg.info.Uses {
			if obj == nil || obj.Pkg() == nil {
				continue
			}
			path := obj.Pkg().Path()
			rawWaitingTest := !inActivity && path == activity && obj.Name() == "WaitsForHuman"
			if rawWaitingTest || (path == owner || strings.HasPrefix(path, owner+"/")) && !allowed[obj] {
				t.Errorf("%s: Activity cannot read %s to choose a member. Put that decision in internal/turntaking (Turn-taking) and render its ActivityJudgement.",
					code.positions.Position(id.Pos()), obj.Name())
			}
		}
	}
}
