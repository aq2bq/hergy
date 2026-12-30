package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/display"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/launcher"
	"github.com/aq2bq/hergy/internal/staffing/startrequest"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/staffing/statefile/launchlog"
)

func TestRexApplyDrift(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	reader := NewReader(ReaderInput{Env: env, Context: t.Context(), Now: fixedOpsTime})
	t.Cleanup(reader.Close)
	if got := reader.Apply(t.Context()); !got.Rex.OK || got.Count != 0 {
		t.Fatalf("fresh boot has drift: %+v", got)
	}
	profile := filepath.Join(f.proj, ".hergy", "profiles.yaml")
	for _, tc := range []struct {
		name, extra string
		how         staffing.Action
	}{
		{"start command changed", "    args: [--model, opus]\n", staffing.Refresh},
		{"pane environment changed", "    env: {FIXTURE_MODE: enabled}\n", staffing.Cannot},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeFile(t, profile, "version: 1\nprofiles:\n  claude-default:\n    kind: claude\n"+tc.extra)
			got := reader.Apply(t.Context())
			if !got.Rex.OK || got.Count == 0 || len(got.Instances) != 1 || len(got.Instances[0].Members) == 0 {
				t.Fatalf("apply = %+v", got)
			}
			if tc.how == staffing.Refresh {
				out := mustRun(t, "apply", "--dry")
				if !strings.Contains(out, "restart (the conversation goes)") || strings.Contains(out, "restarted:") {
					t.Fatalf("restart dry plan = %s", out)
				}
			}
			for _, row := range got.Instances[0].Members {
				if row.How != tc.how || row.CanApply != (tc.how != staffing.Cannot) ||
					row.ConversationLost != (tc.how == staffing.Refresh) || (tc.how == staffing.Cannot && row.WhyNot == "") {
					t.Fatalf("apply member = %+v, want %v", row, tc.how)
				}
			}
		})
	}
}

func TestRexRepromptKeepsStartDriftWithoutLaunchHistory(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeamWithLegacyReceipts(t, env)
	before := teamState(t, "demo")
	log, err := launchlog.Open()
	if err != nil {
		t.Fatal(err)
	}
	role := filepath.Join(f.proj, ".hergy", "roles", "lead.md")
	writeFile(t, role, readFile(t, role)+"\n- Read the synthetic outline first.\n")
	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"),
		"version: 1\nprofiles:\n  claude-default:\n    kind: claude\n    args: [--model, opus]\n")

	reader := newActivityRead(env)
	reader.now = fixedOpsTime
	planBefore := reader.Apply(t.Context())
	receiptBefore, err := reader.PromptHistory(env.ProjectRoot, "demo", "project", "lead", "demo")
	if err != nil || receiptBefore.Status != "recorded" {
		t.Fatalf("prompt history before deleting launch log = %+v, %v", receiptBefore, err)
	}
	if err := os.RemoveAll(log.Dir()); err != nil {
		t.Fatal(err)
	}
	if planAfter := reader.Apply(t.Context()); !reflect.DeepEqual(planAfter, planBefore) {
		t.Fatal("deleting the launch log changed the apply plan")
	}
	receiptAfter, err := reader.PromptHistory(env.ProjectRoot, "demo", "project", "lead", "demo")
	if err != nil || !reflect.DeepEqual(receiptBefore, receiptAfter) {
		t.Fatalf("deleting the launch log changed prompt history: %v", err)
	}

	at := activityNow.Add(time.Minute)
	in := MemberInput{Env: env, Instance: opsTeam(t, "demo"), Member: "lead", Timeout: 2000, Now: func() time.Time { return at }}
	if _, err := Reprompt(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	var sent struct {
		Text string `json:"Text"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, "last-prompt.json"))), &sent); err != nil {
		t.Fatal(err)
	}
	after := teamState(t, "demo")
	older, ok := before.ReceiptsByName()["demo-lead"]
	current, found := after.ReceiptsByName()["demo-lead"]
	if !ok || !found || !current.Time.Equal(at) || older.Start != current.Start || older.Env != current.Env || after.Generation() != before.Generation() {
		t.Fatalf("reprompt receipts: old=%+v new=%+v", older, current)
	}
	if sent.Text == current.Prompt || !strings.HasSuffix(sent.Text, current.Prompt) ||
		!strings.Contains(current.Prompt, "Read the synthetic outline first.") {
		t.Fatalf("reprompt did not send a preamble before the recorded body: %+v", sent)
	}
	got := reader.Apply(t.Context())
	if !got.Rex.OK || len(got.Instances) != 1 || got.Count == 0 {
		t.Fatalf("reprompt hid start drift: %+v", got)
	}
	for _, row := range got.Instances[0].Members {
		if row.How != staffing.Refresh {
			t.Errorf("reprompt left non-start drift: %+v", row)
		}
	}
	records, err := log.Read()
	if err != nil || len(records) != 1 || records[0].Command != launchlog.CommandReprompt || records[0].Instance != "demo" {
		t.Fatalf("reprompt history = %+v, %v", records, err)
	}
	if err := os.RemoveAll(log.Dir()); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"), "version: 1\nprofiles:\n  claude-default:\n    kind: claude\n")
	peer := filepath.Join(f.proj, ".hergy", "roles", "builder.md")
	writeFile(t, peer, readFile(t, peer)+"\n- Review the second synthetic outline.\n")
	if result, err := Apply(t.Context(), ApplyInput{Env: env, Now: fixedOpsTime, Timeout: 2000,
		Selection: staffing.ApplySelectionInput{Policy: staffing.ContinueAvailable}}); err != nil || result.FinalError != nil {
		t.Fatalf("apply depended on launch history: %v, %v", err, result.FinalError)
	}
	if builder := teamState(t, "demo").ReceiptsByName()["demo-builder"]; !strings.Contains(builder.Prompt, "Review the second synthetic outline.") {
		t.Fatal("apply missed the edited builder prompt after removing launch history")
	}

}

func TestApplyRejectsAPlanFromBeforeTheTeamWasStartedAgain(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	seedTopologyRun(t, "demo")
	before := teamState(t, "demo")
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.End(before.Name()); err != nil {
		t.Fatal(err)
	}
	seedTopologyRun(t, "demo")
	after := teamState(t, "demo")
	if before.Generation() == after.Generation() {
		t.Fatal("replacement did not start a new generation")
	}
	planned := RunningInstance{Name: fixtureSeen("demo"), state: before}
	_, err = applyInstanceState(planned)
	refusal, ok := errors.AsType[*Refusal](err)
	if !ok || refusal.Kind != "conflict" {
		t.Fatalf("stale apply plan = %v", err)
	}
}

func TestRexApplyPlansResendAndStartAndLeavesAWorkingMember(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	teamYAML := filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml")
	original := readFile(t, teamYAML)
	oneMember := strings.ReplaceAll(original, "  - name: builder\n    role: builder\n    profile: claude-default\n", "")
	oneMember = strings.ReplaceAll(oneMember, "  - lead -> builder\n", "")
	oneMember = strings.ReplaceAll(oneMember, "  - builder -> lead\n", "")
	if oneMember == original {
		t.Fatal("fixture template has no builder to remove")
	}
	writeFile(t, teamYAML, oneMember)

	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeamWithLegacyReceipts(t, env)
	writeFile(t, teamYAML, original)
	profile := filepath.Join(f.proj, ".hergy", "profiles.yaml")
	writeFile(t, profile, "version: 1\nprofiles:\n  claude-default:\n    kind: claude\n")
	role := filepath.Join(f.proj, ".hergy", "roles", "lead.md")
	writeFile(t, role, readFile(t, role)+"\n- Read the project outline.\n")

	in := ApplyInput{Env: env, Now: fixedOpsTime, Timeout: 2000, Dry: true,
		Selection: staffing.ApplySelectionInput{Policy: staffing.ContinueAvailable}}
	trace := filepath.Join(root, "calls")
	first := readFile(t, trace)
	dry, err := Apply(t.Context(), in)
	if err != nil || dry.FinalError != nil || len(dry.Selection.Selected) != 2 || readFile(t, trace) != first {
		t.Fatalf("dry apply = %+v, %v, calls %q", dry.Selection, err, readFile(t, trace))
	}
	lead := dry.Plan.Members["demo-lead"]
	builder := dry.Plan.Members["demo-builder"]
	if lead.Plan.Action() != staffing.Reprompt || len(lead.Changes) == 0 || builder.Plan.Action() != staffing.Start || len(builder.Changes) != 0 {
		t.Fatalf("apply choices = %v (%d changes), %v (%d changes)", lead.Plan.Action(), len(lead.Changes), builder.Plan.Action(), len(builder.Changes))
	}

	statusFile := filepath.Join(root, testDemoRexBlockID(t, "demo-lead")+".status")
	for _, status := range []string{"working", "error", "future-status", ""} {
		t.Run(status, func(t *testing.T) {
			writeFile(t, statusFile, teststate.LaunchStatus(status))
			partial, err := Apply(t.Context(), in)
			planned := partial.Plan.Members["demo-lead"]
			if err != nil || partial.FinalError == nil || len(partial.Selection.Selected) != 1 ||
				len(partial.Selection.Remaining) != 1 || planned.Plan.Action() != staffing.Cannot || planned.WhyNot == "" {
				t.Fatalf("dry apply with lead status %q = %+v, %v, %v", status, partial.Selection, partial.FinalError, err)
			}
			explicit := in
			explicit.Selection = staffing.ApplySelectionInput{Policy: staffing.RequireWholeSelection, Names: []string{"demo-lead"}}
			if _, err := Apply(t.Context(), explicit); err == nil {
				t.Fatalf("selection accepted the lead with status %q", status)
			}
		})
	}
}

func TestRexApplyRecordsOnlyConfirmedPrompts(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeamWithLegacyReceipts(t, env)
	before := teamState(t, "demo").ReceiptsByName()
	role := filepath.Join(f.proj, ".hergy", "teams", "demo", "agreement.md")
	writeFile(t, role, readFile(t, role)+"\n- Read the project outline first.\n")
	writeFile(t, filepath.Join(root, "no-receipt-demo-lead"), "")
	trace := filepath.Join(root, "calls")
	original := readFile(t, trace)
	var applied []string
	in := ApplyInput{Env: env, Now: fixedOpsTime, Timeout: 2000, Selection: staffing.ApplySelectionInput{Policy: staffing.ContinueAvailable},
		Observe: func(e Event) {
			if e.Applied != nil {
				applied = append(applied, e.Applied.Member.Start.Name.String())
			}
		}}
	_, err := Apply(t.Context(), in)
	if err == nil || len(applied) != 1 || applied[0] != "demo-builder" {
		t.Fatalf("partially received apply = %v, confirmed = %v", err, applied)
	}
	after := teamState(t, "demo").ReceiptsByName()
	if after["demo-lead"].Prompt != before["demo-lead"].Prompt ||
		!strings.Contains(after["demo-builder"].Prompt, "Read the project outline first.") {
		t.Fatalf("apply updated wrong receipts: lead command %q, builder command %q", after["demo-lead"].Command, after["demo-builder"].Command)
	}
	if got := strings.TrimPrefix(readFile(t, trace), original); strings.Count(got, "prompt ") != 2 {
		t.Fatalf("partial apply attempts = %q", got)
	}
}

func TestRexUndeliveredAliasCanReprompt(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	marker := filepath.Join(root, "no-receipt-alias-lead")
	writeFile(t, marker, "")
	in := StartInput{Env: env, Now: fixedOpsTime, Request: startrequest.Request{Template: fixtureTemplateName(), Name: "alias",
		Destination: place.ExistingRexSession(teststate.LaunchSession), Timeout: 2000}}
	_, err := StartInstance(t.Context(), in)
	if err == nil || !launcher.IsUndelivered(err) {
		t.Fatalf("startup receipt result = %v", err)
	}
	boot := teamState(t, "alias")
	bootMembers := boot.ReceiptsByName()
	if len(bootMembers) != 1 || bootMembers["alias-builder"].Command != launchlog.CommandUp {
		t.Fatalf("partly received startup has %d receipts, builder command %q", len(bootMembers), bootMembers["alias-builder"].Command)
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	inMember := MemberInput{Env: env, Instance: opsTeam(t, "alias"), Member: "lead", Now: fixedOpsTime, Timeout: 2000}
	if _, err := Reprompt(t.Context(), inMember); err != nil {
		t.Fatal(err)
	}
	ready := teamState(t, "alias")
	readyMembers := ready.ReceiptsByName()
	if ready.Generation() != boot.Generation() || len(readyMembers) != 2 ||
		readyMembers["alias-lead"].Command != launchlog.CommandReprompt || readyMembers["alias-builder"].Command != launchlog.CommandUp {
		t.Fatalf("reprompt changed the wrong receipt: lead=%q builder=%q", readyMembers["alias-lead"].Command, readyMembers["alias-builder"].Command)
	}
	bootstrap := boot.Staffing().Registration().Bootstrap
	if len(bootstrap) != 2 || !slices.ContainsFunc(bootstrap, func(outcome staffing.PromptOutcome) bool {
		return outcome.Agent.Member.Name == "alias-lead" && outcome.Result == staffing.ReceiptUnconfirmed
	}) {
		t.Fatalf("startup bootstrap = %+v", bootstrap)
	}
	if got := ready.Staffing().Registration().Bootstrap; !slices.Equal(got, bootstrap) {
		t.Fatalf("successful reprompt changed bootstrap: got %+v, want %+v", got, bootstrap)
	}
	for _, tc := range []struct {
		marker      string
		undelivered bool
	}{
		{marker: "fail-prompt-alias-lead"},
		{marker: "no-receipt-alias-lead", undelivered: true},
	} {
		t.Run(tc.marker, func(t *testing.T) {
			marker := filepath.Join(root, tc.marker)
			writeFile(t, marker, "")
			t.Cleanup(func() {
				if err := os.Remove(marker); err != nil {
					t.Error(err)
				}
			})
			if _, err := Reprompt(t.Context(), inMember); err == nil || launcher.IsUndelivered(err) != tc.undelivered {
				t.Fatalf("failed reprompt = %v, want undelivered = %t", err, tc.undelivered)
			}
			saved := teamState(t, "alias")
			if got := saved.Staffing().Registration().Bootstrap; !slices.Equal(got, bootstrap) {
				t.Fatalf("failed reprompt changed bootstrap: got %+v, want %+v", got, bootstrap)
			}
			if got := saved.ReceiptsByName(); !reflect.DeepEqual(got, readyMembers) {
				t.Fatalf("failed reprompt changed confirmed receipts: got %+v, want %+v", got, readyMembers)
			}
		})
	}
	log, err := launchlog.Open()
	if err != nil {
		t.Fatal(err)
	}
	records, err := log.Read()
	if err != nil || len(records) != 2 || records[0].Command != launchlog.CommandUp || records[1].Command != launchlog.CommandReprompt ||
		records[0].Instance != "alias" || records[1].Instance != "alias" {
		t.Fatalf("alias launch history = %+v, %v", records, err)
	}
}

func TestRexRefreshRecordsEnvironmentOfReplacementBlock(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	teststate.RexLaunch(t)
	env := serveEnv(t)
	path := filepath.Join(f.proj, ".hergy", "profiles.yaml")
	profiles := "version: 1\nprofiles:\n  claude-default:\n    kind: claude\n    env: {FIXTURE_MODE: "
	writeFile(t, path, profiles+"original}\n")
	startRexTestTeam(t, env, "demo")
	before := teamState(t, "demo")
	writeFile(t, path, profiles+"edited}\n")
	in := MemberInput{Env: env, Instance: opsTeam(t, "demo"), Member: "lead", Now: fixedOpsTime, Timeout: 2000}
	for _, all := range []bool{false, true} {
		in.Dry, in.All = true, all
		res, err := Refresh(t.Context(), in)
		if err != nil || res.Plan.Next == "" || !strings.HasSuffix(res.Plan.Next, " --team demo") {
			t.Fatalf("refresh --dry, all=%t: %+v, %v", all, res.Plan, err)
		}
	}
	for _, command := range []string{"refresh", "reprompt"} {
		for _, recipient := range []string{"lead", "--all"} {
			out := mustRun(t, command, recipient, "--team", "demo", "--dry")
			if !strings.HasSuffix(out, "next: "+command+" "+recipient+" --team demo\n") {
				t.Fatalf("%s --dry ended with the wrong next command:\n%s", command, out)
			}
		}
	}

	in.All, in.Dry = false, false
	if _, err := Refresh(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	after := teamState(t, "demo").ReceiptsByName()["demo-lead"]
	originalBlock, _ := before.RexAttempt("demo-lead")
	replacementBlock, _ := teamState(t, "demo").RexAttempt("demo-lead")
	if after.Env == before.ReceiptsByName()["demo-lead"].Env || after.Command != launchlog.CommandRefresh ||
		originalBlock.BlockID == "" || replacementBlock.BlockID == "" || originalBlock.BlockID == replacementBlock.BlockID {
		t.Fatalf("refresh did not record the replacement block environment: %s -> %s, command %q", originalBlock.BlockID, replacementBlock.BlockID, after.Command)
	}
	result, err := Apply(t.Context(), ApplyInput{Env: env, Now: fixedOpsTime, Dry: true, Selection: staffing.ApplySelectionInput{Policy: staffing.ContinueAvailable}})
	if err != nil || result.Plan.Members["demo-lead"].Plan.Changed() || result.Plan.Members["demo-builder"].Plan.Action() != staffing.Cannot {
		t.Fatalf("replacement env drift changed the wrong member: %v", err)
	}
}

func TestRexRepromptKeepsTheGenerationItResolved(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	before := teamState(t, "demo")
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	trace := filepath.Join(root, "calls")
	original := readFile(t, trace)
	changed := false
	in := MemberInput{Env: env, Instance: opsTeam(t, "demo"), Member: "lead", Now: fixedOpsTime, Timeout: 2000}
	in.Observe = func(e Event) {
		if e.Plan == nil {
			return
		}
		if err := store.End(before.Name()); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Begin(before.Name(), before.Launch()); err != nil {
			t.Fatal(err)
		}
		changed = true
	}
	_, err = Reprompt(t.Context(), in)
	replacement := teamState(t, "demo")
	if !changed || !errors.Is(err, staffingfile.ErrRunChanged) || replacement.Generation() == before.Generation() ||
		len(replacement.Members()) != 0 || readFile(t, trace) != original {
		t.Fatalf("stale reprompt changed replacement: saw change=%t, err=%v, members=%d", changed, err, len(replacement.Members()))
	}
}

func TestReceiptKeepsTheRulesThatBuiltTheDeliveredPrompt(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeamWithLegacyReceipts(t, env)
	resolved := readTopologyTeam(t, "demo")
	start, err := resolved.Member("a")
	if err != nil {
		t.Fatal(err)
	}
	role := filepath.Join(f.proj, ".hergy", "roles", "lead.md")
	original := readFile(t, role)
	writeFile(t, role, "- Written after the prompt was built.\n")
	var warnings recordingWarnings
	l, err := operationLauncher(t.Context(), resolved, 2000, promptRecording(resolved, launchlog.CommandReprompt, fixedOpsTime, &warnings), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Reprompt([]staffing.MemberStart{*start}, nil); err != nil || warnings.state != nil {
		t.Fatalf("resend = %v, save = %v", err, warnings.state)
	}
	receipt := teamState(t, "demo").ReceiptsByName()["demo-a"]
	if receipt.Command != launchlog.CommandReprompt || staffingfile.ToReceipt(receipt).DocumentTexts()[role] != original || strings.Contains(receipt.Prompt, "Written after the prompt was built") {
		t.Fatal("receipt recorded rules written after the prompt was built")
	}
}

func TestRexApplyDryNamesChangedDocumentsAndOnlyAvailableMembersRun(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeamWithLegacyReceipts(t, env)
	roleDir := filepath.Join(f.proj, ".hergy", "roles")
	for _, member := range []string{"lead", "builder"} {
		path := filepath.Join(roleDir, member+".md")
		writeFile(t, path, readFile(t, path)+"\n- Read the sample outline for "+member+".\n")
	}
	trace := filepath.Join(root, "calls")
	original := readFile(t, trace)
	out := mustRun(t, "apply", "--dry")
	for _, want := range []string{"Plan:", "resend (the conversation stays)", "lead.md", "builder.md"} {
		if !strings.Contains(out, want) {
			t.Fatalf("dry plan omitted %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "resent:") || strings.Contains(out, "applied ") || readFile(t, trace) != original {
		t.Fatalf("dry plan executed an apply: %s", out)
	}
	writeFile(t, filepath.Join(root, testDemoRexBlockID(t, "demo-lead")+".status"), teststate.LaunchStatus("working"))
	t.Setenv("REX_BLOCK", teststate.LaunchCaller)
	if out, stderr, code := run("apply", "--dry"); code != 1 || !strings.Contains(out, "lead") || stderr == "" ||
		readFile(t, trace) != original {
		t.Fatalf("partial dry apply = %d %s\n%s", code, out, stderr)
	}
	if out, stderr, code := run("apply"); code != 1 || !strings.Contains(out, "builder") || stderr == "" {
		t.Fatalf("partial live apply = %d %s\n%s", code, out, stderr)
	}
	got := teamState(t, "demo").ReceiptsByName()
	if got["demo-lead"].Command != launchlog.CommandUp || got["demo-builder"].Command != launchlog.CommandApply ||
		strings.Count(strings.TrimPrefix(readFile(t, trace), original), "prompt ") != 1 {
		t.Fatalf("partial apply changed the wrong recipients: lead %q builder %q", got["demo-lead"].Command, got["demo-builder"].Command)
	}
}

func TestRunTopologyMemberTurnsReachThePlanAndDisappearOnReplacement(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	teststate.RexLaunch(t)
	startRexTestTeam(t, serveEnv(t), "demo")
	original := openFigure(t, "demo")
	a, b, helper := memberNodeID("a"), memberNodeID("b"), memberNodeID("helper")
	edits := []settings.TemplateEdit{settings.AddMember("helper", "lead", "claude-default"),
		settings.AddEdgeEdit{From: a, To: helper}, settings.AddEdgeEdit{From: helper, To: b}}
	if _, bad := original.Save(original.Hash, edits[:1], false); bad == nil {
		t.Fatal("saved a run member with no turn")
	}
	if _, bad := original.Save(original.Hash, []settings.TemplateEdit{settings.DescriptionEdit{Text: "other"}}, false); bad == nil {
		t.Fatal("accepted a change to the run's description")
	}
	saved, bad := original.Save(original.Hash, edits, false)
	if bad != nil {
		t.Fatal(bad)
	}
	current := readTopologyTeam(t, "demo")
	start, err := current.Member("helper")
	if err != nil || !strings.Contains(start.Prompt, "demo-b") {
		t.Fatalf("helper plan omitted edited turns: %v", err)
	}
	plan := topologyDelivery(t, "demo")
	member := plan.Instances[0].Members
	if !slices.ContainsFunc(member, func(m ApplyMember) bool { return m.Name == "demo-helper" && m.How == staffing.Start }) {
		t.Fatalf("edited topology not in apply plan: %+v", plan)
	}
	result, err := Apply(t.Context(), ApplyInput{Env: serveEnv(t), Now: fixedOpsTime, Timeout: 2000,
		Selection: staffing.ApplySelectionInput{Instance: "demo", Names: []string{"demo-helper"}}})
	if err != nil || result.FinalError != nil {
		t.Fatalf("apply edited topology = %v, %v", err, result.FinalError)
	}
	if receipt := teamState(t, "demo").ReceiptsByName()["demo-helper"]; !strings.Contains(receipt.Prompt, "demo-b") {
		t.Fatal("added member's receipt omitted its turn to demo-b")
	}
	state := teamState(t, "demo")
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.End(state.Name()); err != nil {
		t.Fatal(err)
	}
	if _, bad := saved.Save(saved.Hash, nil, true); bad == nil || bad.Status != 409 {
		t.Fatalf("stopped run reset = %v", bad)
	}
	seedTopologyRun(t, "demo")
	if _, bad := saved.Save(saved.Hash, nil, true); bad == nil || bad.Status != 409 {
		t.Fatalf("save from the old screen after same-name replacement = %v, want 409", bad)
	}
	next := openFigure(t, "demo")
	if next.Modified || next.Hash == original.Hash || next.Text != original.Text {
		t.Fatal("replacement inherited the old run's topology")
	}
}

func TestRexDeliveryDoesNotIncludeAnotherMembersDocumentInTheDiff(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	path := filepath.Join(f.proj, ".hergy", "roles", "builder.md")
	writeFile(t, path, readFile(t, path)+"\n- Only builder should see this change.\n")
	r := newActivityRead(env)
	r.now = fixedOpsTime
	plan := r.plan(t.Context(), activityNow)
	lead, builder := plan.Members["demo-lead"], plan.Members["demo-builder"]
	if lead.Plan.Changed() || len(lead.Changes) != 0 || !builder.Plan.Changed() || len(builder.Changes) == 0 {
		t.Fatalf("drift included the peer's document: lead changes=%+v, builder changes=%+v", lead.Changes, builder.Changes)
	}
	cat := env.Catalog(source.Disk{})
	current, err := ReadTemplate(cat, env.ProjectRoot, "demo", "demo")
	if err != nil {
		t.Fatal(err)
	}
	preambles := resendPreambles(cat, env.ProjectRoot, current, current.Starts)
	if preambles["demo-lead"] != "" {
		t.Fatal("reprompt added the builder's document diff to the lead prompt")
	}
}

func TestRexApplyReturnsTypedStartupFailureAcrossSelectionPolicies(t *testing.T) {
	for _, policy := range []staffing.ApplyPolicy{staffing.ContinueAvailable, staffing.RequireWholeSelection} {
		t.Run(fmt.Sprint(policy), func(t *testing.T) {
			f := newFixture(t)
			receiptTeam(t, f)
			root := teststate.RexLaunch(t)
			env := serveEnv(t)
			startRexTestTeam(t, env, "demo")
			writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"),
				"version: 1\nprofiles:\n  claude-default:\n    kind: claude\n    args: [--model, changed]\n")
			writeFile(t, filepath.Join(root, "fail-run"), "demo-b\n")
			_, err := Apply(t.Context(), ApplyInput{Env: env, Now: fixedOpsTime, Timeout: 2000, Selection: staffing.ApplySelectionInput{
				Policy: policy, Names: []string{"demo-a", "demo-b", "demo-c"}}})
			failure, ok := errors.AsType[*display.LaunchFailure](err)
			if !ok || failure.Failed.Member != "demo-b" || !slices.Equal(failure.Failed.Started, []string{"demo-a"}) ||
				!strings.Contains(failure.Command, "apply") || !strings.Contains(err.Error(), "refused start") {
				t.Fatalf("typed apply startup failure = %v", err)
			}
			if failure.Failed.Panes != 3 {
				t.Errorf("apply left %d panes, want 3", failure.Failed.Panes)
			}
			for _, want := range []string{"demo-b failed to start", "Started: demo-a.", "Left behind: tab demo and 3 pane(s)."} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("apply failure omitted %q: %s", want, err)
				}
			}
		})
	}
}

func TestRexCLIApplyAddsOnlyTheSelectedMember(t *testing.T) {
	env, root := prepareApplyWithNewMember(t)
	t.Setenv("REX_BLOCK", teststate.LaunchCaller)
	trace := filepath.Join(root, "calls")
	before := readFile(t, trace)
	out := mustRun(t, "apply", "builder", "--team", "demo")
	if !strings.Contains(out, "applied builder: started it\n") || strings.Contains(out, "next:") {
		t.Fatalf("apply builder = %s", out)
	}
	calls := strings.TrimPrefix(readFile(t, trace), before)
	if !strings.Contains(calls, "run demo-builder ") || strings.Count(calls, "prompt ") != 1 || !strings.Contains(calls, "prompt demo-builder\n") {
		t.Fatalf("apply builder calls = %s", calls)
	}
	checkApplyHistory(t, env, "demo-builder")
}

func TestRexCLIApplyContinuesAfterAnUnconfirmedRestart(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"),
		"version: 1\nprofiles:\n  claude-default:\n    kind: claude\n    args: [--model, changed]\n")
	writeFile(t, filepath.Join(root, "no-receipt-demo-b"), "")
	t.Setenv("REX_BLOCK", teststate.LaunchCaller)
	trace := filepath.Join(root, "calls")
	before := readFile(t, trace)
	out, stderr, code := run("apply", "--team", "demo")
	if code != 1 || !strings.Contains(stderr, "demo-b") ||
		!strings.Contains(out, "restarted: demo-a, demo-c\n") ||
		!strings.Contains(out, "applied a:") || !strings.Contains(out, "applied c:") || strings.Contains(out, "applied b:") {
		t.Fatalf("apply with missing receipt = exit %d\nstdout: %s\nstderr: %s", code, out, stderr)
	}
	var prompts []string
	for line := range strings.SplitSeq(strings.TrimPrefix(readFile(t, trace), before), "\n") {
		if member, ok := strings.CutPrefix(line, "prompt "); ok {
			prompts = append(prompts, member)
		}
	}
	if want := []string{"demo-a", "demo-b", "demo-c"}; !slices.Equal(prompts, want) {
		t.Fatalf("prompts after apply = %v, want %v", prompts, want)
	}
	checkApplyHistory(t, env, "demo-a", "demo-c")
}
