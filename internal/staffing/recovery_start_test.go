package staffing

import (
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
)

func TestRecoveryStartPrefersTheTemplateThenTheSavedHire(t *testing.T) {
	team, _ := name.ParseInstanceName("demo")
	member, _ := name.ParseMemberName("lead")
	label, _ := team.Member(member)
	configured := MemberStart{Name: label, Kind: agentkind.FromProfile("claude"), Prompt: "original prompt"}
	launch := Restore(Registration{Ref: "launch", Hires: []Hire{
		{Name: "demo-lead", Purpose: "old purpose", From: "old hirer"},
		{Name: "demo-worker", Purpose: "review", From: "demo-lead"},
	}})
	if result := launch.RecoveryStart(team, []MemberStart{configured}, "demo-lead"); result.Configured == nil ||
		result.Configured.Prompt != configured.Prompt || result.Hired != nil {
		t.Fatalf("definition plan = %+v", result)
	}
	want := RecoveryHire{Short: "worker", Purpose: "review", From: "demo-lead"}
	if result := launch.RecoveryStart(team, []MemberStart{configured}, "demo-worker"); result.Hired == nil ||
		*result.Hired != want || result.Configured != nil {
		t.Fatalf("hire plan = %+v, want %+v", result, want)
	}
	if result := launch.RecoveryStart(team, []MemberStart{configured}, "absent"); result != (RecoveryStart{}) {
		t.Fatalf("unregistered start = %+v", result)
	}
	agent := Agent{Kind: configured.Kind}
	if !agent.MatchesRecoveryStart(configured, true) || agent.MatchesRecoveryStart(configured, false) ||
		agent.MatchesRecoveryStart(MemberStart{Kind: agentkind.FromProfile("codex")}, true) {
		t.Fatal("recovery start did not require a found, matching driver")
	}
}

func TestDownRecordsUseTheAppropriateRegistrationGuard(t *testing.T) {
	team, _ := name.ParseInstanceName("registered")
	observed, _ := name.ParseInstanceName("observed")
	tracked := Restore(Registration{Ref: "launch", Instance: team.String()})
	untracked := Restore(Registration{Ref: "", Instance: team.String()})
	for _, tc := range []struct {
		launch *Launch
		label  string
		want   DownRecordScope
		team   name.InstanceName
	}{
		{tracked, "observed", RegisteredDownRecords, team},
		{nil, "observed", UnregisteredDownRecords, observed},
		{untracked, "observed", UnregisteredDownRecords, observed},
		{nil, "legacy.team", LegacyDownRecords, name.InstanceName{}},
	} {
		if got, team := tc.launch.DownRecords(tc.label); got != tc.want || team != tc.team {
			t.Errorf("%+v: record scope=%v team=%q", tc, got, team)
		}
	}
}
