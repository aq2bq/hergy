package staffing

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/settings"
)

func TestPlanHireUsesTheSelectedMembersCurrentPurpose(t *testing.T) {
	teamInstance, err := name.ParseInstanceName("demo")
	if err != nil {
		t.Fatal(err)
	}
	purpose, err := name.ParsePurpose("review")
	if err != nil {
		t.Fatal(err)
	}
	starts := make([]MemberStart, 0, 2)
	for _, raw := range []string{"lead", "other"} {
		member, err := name.ParseMemberName(raw)
		if err != nil {
			t.Fatal(err)
		}
		label, err := teamInstance.Member(member)
		if err != nil {
			t.Fatal(err)
		}
		starts = append(starts, MemberStart{Name: label, Short: member.Short(),
			Workers: []settings.WorkerSlot{{From: raw, Purpose: purpose, Profile: raw + "-profile"}},
		})
	}
	got := PlanHire(teamInstance, starts, "helper", "review", "demo-other")
	if got.Refusal() != 0 || got.Agent().String() != "demo-helper" || got.Worker().String() != "helper" ||
		got.Hirer() != &starts[1] || got.Profile() != "other-profile" {
		t.Fatalf("explicit hire = %+v", got)
	}
	ambiguous := PlanHire(teamInstance, starts, "helper", "review", "")
	if ambiguous.Refusal() != HireAmbiguousMember || !slices.Equal(ambiguous.Alternatives(), []name.ShortName{starts[0].Short, starts[1].Short}) {
		t.Fatalf("ambiguous hire = %+v", ambiguous)
	}
	for _, tc := range []struct {
		worker, purpose, from string
		want                  HireRefusal
	}{
		{"lead", "review", "", HireNameUsedByMember},
		{"helper", "review", "absent", HireUnknownMember},
		{"helper", "other-purpose", "lead", HirePurposeOutsideMember},
		{"helper", "other-purpose", "", HireNoMemberForPurpose},
		{"bad/name", "review", "", HireInvalidWorkerName},
	} {
		if got := PlanHire(teamInstance, starts, tc.worker, tc.purpose, tc.from); got.Refusal() != tc.want {
			t.Errorf("hire %+v: refusal = %v, want %v", tc, got.Refusal(), tc.want)
		}
	}
	if found, ok := FindMemberStart(starts, "other"); !ok || found != &starts[1] {
		t.Fatalf("short name matched %+v, %t", found, ok)
	}
	launch := Restore(Registration{Ref: "run", Hires: []Hire{{Name: "demo-other", Time: time.Unix(10, 0)}}})
	if label, conflict := launch.WorkerNameCollision(starts); !conflict || label != "demo-other" {
		t.Fatalf("collision = %q, %t", label, conflict)
	}
}

func TestLaunchObservationsOnlyApplyToThePlacedInvocation(t *testing.T) {
	launch := Restore(Registration{Ref: "run"})
	kind := agentkind.FromProfile("codex")
	start, err := launch.Stage("lead", "id", kind, ConversationSelection{Ref: "chosen"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := launch.Stage("lead", "second", kind, ConversationSelection{}); !errors.Is(err, ErrRunChanged) {
		t.Fatalf("duplicate start = %v", err)
	}
	if _, err := launch.RecordPromptResult(PromptInput{Agent: AgentRef{launch.Member("lead"), "id", "pane"}, Operation: PromptInitial}, ReceiptConfirmed, time.Time{}); !errors.Is(err, ErrRunChanged) {
		t.Fatalf("bootstrap before placement = %v", err)
	}
	if err := launch.Place(start, "window", "pane", "hint"); err != nil {
		t.Fatal(err)
	}
	current, ok := launch.AgentAt("lead", "id", "pane")
	if !ok || current.Conversation.RexRecorded() != "hint" {
		t.Fatalf("placement = %+v, %t", current, ok)
	}
	stale := current.Ref
	stale.Pane = "old"
	if _, ok := launch.CurrentAgent(stale); ok {
		t.Fatal("stale pane resolved to the current agent")
	}
	if _, ok := launch.AgentAt("lead", "old", "pane"); ok {
		t.Fatal("an old invocation resolved to the current pane")
	}
	if exit, ok := launch.ObserveAgentExit(stale); exit.Valid() || ok {
		t.Fatal("stale pane recorded an exit")
	}
	if exit, ok := launch.ObserveAgentExit(current.Ref); !ok || !exit.Valid() || exit.Agent() != current.Ref {
		t.Fatalf("exit for the current agent = %+v, %t", exit, ok)
	}
	if _, err := launch.ReportConversation(stale, agentkind.FromProfile("codex"), "old"); !errors.Is(err, ErrRunChanged) {
		t.Fatalf("stale conversation = %v", err)
	}
	if changed, err := launch.ReportConversation(current.Ref, current.Kind, "reported"); err != nil || !changed {
		t.Fatalf("current conversation changed = %t, err = %v", changed, err)
	}
	if changed, err := launch.ReportConversation(current.Ref, current.Kind, "reported"); err != nil || changed {
		t.Fatalf("unchanged conversation changed = %t, err = %v", changed, err)
	}
	current, ok = launch.CurrentAgent(current.Ref)
	if !ok || current.Conversation.RexRecorded() != "reported" || current.Conversation.Selected.Ref != "chosen" {
		t.Fatalf("reported conversation = %+v, %t", current.Conversation, ok)
	}
	for _, result := range []ReceiptResult{ReceiptUnconfirmed, ReceiptRefused, ReceiptConfirmed} {
		if _, err := launch.RecordPromptResult(PromptInput{Agent: current.Ref, Operation: PromptInitial}, result, time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	got := launch.Registration().Bootstrap
	if !slices.Equal(got, []PromptOutcome{{current.Ref, ReceiptUnconfirmed}, {current.Ref, ReceiptRefused}, {current.Ref, ReceiptConfirmed}}) {
		t.Fatalf("bootstrap outcomes = %+v", got)
	}
}

func TestUpMayReplaceOnlyPublishedLaunchesWithNoVisiblePane(t *testing.T) {
	for _, reserved := range []bool{false, true} {
		launch := Restore(Registration{Ref: "run", Instance: "demo", Reserved: reserved, Invocations: map[string]Invocation{
			"demo-lead": {ID: "id", Label: "demo-lead", Pane: "pane"},
		}})
		plan := launch.PlanDown()
		visible, _ := plan.CheckClosed([]PaneRef{"pane"}, time.Time{}, time.Time{})
		absent, _ := plan.CheckClosed(nil, time.Time{}, time.Time{})
		if launch.CanUpWithInstanceName(LaunchDown{}) || launch.CanUpWithInstanceName(visible) {
			t.Errorf("up accepted an unconfirmed absence with reserved=%t", reserved)
		}
		if got := launch.CanUpWithInstanceName(absent); got == reserved {
			t.Errorf("up with reserved=%t and confirmed absence = %t", reserved, got)
		}
	}
}

func TestWorkerDownNeedsCurrentHireOrSamePaneEvidence(t *testing.T) {
	const label = "demo-worker"
	legacy := Hire{Name: label}
	launch := Restore(Registration{Ref: "run", Hires: []Hire{legacy}})
	plan, ok := launch.PlanWorkerDown(label)
	if !ok || !plan.Valid() || launch.OwnsWorkerDown(plan) {
		t.Fatalf("unproved legacy worker was treated as current: %+v", plan)
	}
	if _, ok := launch.HiredWorker("absent"); ok {
		t.Fatal("found a nonexistent hire")
	}
	if found, ok := launch.HiredWorker(label); !ok || found != legacy {
		t.Fatalf("legacy hire = %+v, %t", found, ok)
	}
	launch = Restore(Registration{Ref: "run", Hires: []Hire{legacy}, Invocations: map[string]Invocation{
		label: {Label: label, ID: "id", Pane: "pane"},
	}})
	plan, ok = launch.PlanWorkerDown(label)
	if !ok || !launch.OwnsWorkerDown(plan) || !slices.Equal(plan.Panes(), []PaneRef{"pane"}) {
		t.Fatalf("plan for the same pane = %+v", plan)
	}
	if err := launch.FinishWorkerDown(plan); err != nil {
		t.Fatal(err)
	}
	if _, ok := launch.HiredWorker(label); ok {
		t.Fatal("finished down kept the hire")
	}
}

func TestPaneEnvironmentKeepsTheActorAndSignalSeparateFromProfile(t *testing.T) {
	profile := map[string]string{"GY_ACTOR": "profile", "OPTION": "profile-only"}
	env := PaneEnv(profile, "demo-lead")
	if env["GY_ACTOR"] != "demo-lead" || profile["GY_ACTOR"] != "profile" {
		t.Fatalf("pane actor=%q, profile actor=%q", env["GY_ACTOR"], profile["GY_ACTOR"])
	}
	start := MemberStart{Env: env, Signal: Signal{Env: map[string]string{"OPTION": "hook"}}}
	pane := start.PaneEnv()
	if pane["GY_ACTOR"] != "demo-lead" || pane["OPTION"] != "hook" || env["OPTION"] != "profile-only" {
		t.Fatalf("pane=%v, planned env=%v", pane, env)
	}
}
