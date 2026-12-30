package app

import (
	"context"
	"encoding/json"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/display"

	"github.com/aq2bq/hergy/internal/settings/environment"
	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/display/hqprogress"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/launcher"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/staffing/statefile/launchlog"
	"github.com/aq2bq/hergy/internal/words"
)

func TestRexApplySendsAndStartsInOneOperation(t *testing.T) {
	t.Run("both confirmed", func(t *testing.T) { applyWithNewMember(t, true) })
	t.Run("missing startup receipt", func(t *testing.T) { applyWithNewMember(t, false) })
}

func prepareApplyWithNewMember(t *testing.T) (environment.Env, string) {
	t.Helper()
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
	writeFile(t, teamYAML, strings.Replace(original, "role: builder\n    profile: claude-default", "role: builder\n    profile: added", 1))
	profile := filepath.Join(f.proj, ".hergy", "profiles.yaml")
	writeFile(t, profile, "version: 1\nprofiles:\n  claude-default:\n    kind: claude\n  added:\n    kind: claude\n    env: {MODE: new-pane}\n")
	role := filepath.Join(f.proj, ".hergy", "roles", "lead.md")
	writeFile(t, role, readFile(t, role)+"\n- Read the project outline.\n")

	return env, root
}

func applyWithNewMember(t *testing.T, confirmed bool) {
	t.Helper()
	env, root := prepareApplyWithNewMember(t)
	leadBefore := teamState(t, "demo").ReceiptsByName()["demo-lead"]
	leadBlock := testDemoRexBlockID(t, "demo-lead")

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

	writeFile(t, filepath.Join(root, testDemoRexBlockID(t, "demo-lead")+".status"), teststate.LaunchStatus("working"))
	partial, err := Apply(t.Context(), in)
	if err != nil || partial.FinalError == nil || len(partial.Selection.Selected) != 1 ||
		len(partial.Selection.Remaining) != 1 || partial.Plan.Members["demo-lead"].WhyNot == "" {
		t.Fatalf("dry apply with working lead = %+v, %v, %v", partial.Selection, partial.FinalError, err)
	}
	in.Selection = staffing.ApplySelectionInput{Policy: staffing.RequireWholeSelection, Names: []string{"demo-lead"}}
	if _, err := Apply(t.Context(), in); err == nil {
		t.Fatal("selection accepted the working lead")
	}
	writeFile(t, filepath.Join(root, testDemoRexBlockID(t, "demo-lead")+".status"), teststate.LaunchStatus("idle"))
	in.Selection = staffing.ApplySelectionInput{Policy: staffing.RequireWholeSelection, Names: []string{"demo-builder", "demo-lead", "demo-lead"}}
	in.Dry = false
	if !confirmed {
		writeFile(t, filepath.Join(root, "no-receipt-demo-builder"), "")
	}
	var applied []string
	var output strings.Builder
	in.Observe = func(e Event) {
		output.WriteString(e.Text)
		if e.Applied != nil {
			applied = append(applied, e.Applied.Member.Start.Name.String())
		}
	}
	result, err := Apply(t.Context(), in)
	if (err == nil) != confirmed || (!confirmed && !launcher.IsUndelivered(err)) ||
		result.FinalError != nil || len(result.Selection.Selected) != 2 {
		t.Fatalf("apply selected %d, applied %v, error %v, final error %v", len(result.Selection.Selected), applied, err, result.FinalError)
	}
	wantApplied := []string{"demo-lead"}
	if confirmed {
		wantApplied = append(wantApplied, "demo-builder")
	}
	slices.Sort(applied)
	slices.Sort(wantApplied)
	if !slices.Equal(applied, wantApplied) {
		t.Fatalf("confirmed members = %v, want %v", applied, wantApplied)
	}
	receipts := teamState(t, "demo").ReceiptsByName()
	leadReceipt, builderReceipt := receipts["demo-lead"], receipts["demo-builder"]
	if leadReceipt.Command != launchlog.CommandApply || !strings.Contains(leadReceipt.Prompt, "Read the project outline.") ||
		leadReceipt.Env != leadBefore.Env || testDemoRexBlockID(t, "demo-lead") != leadBlock {
		t.Fatal("apply did not resend to the existing lead in the original pane")
	}
	wantEnv := staffingfile.EnvFingerprint(map[string]string{"MODE": "new-pane", "GY_ACTOR": "demo-builder"})
	if confirmed && (builderReceipt.Command != launchlog.CommandApply || builderReceipt.Env != wantEnv) {
		t.Fatalf("new member receipt: command = %q, env = %q, want env %q", builderReceipt.Command, builderReceipt.Env, wantEnv)
	}
	if !confirmed && builderReceipt.Name != "" {
		t.Fatal("apply recorded an unconfirmed bootstrap")
	}
	if got := strings.TrimPrefix(readFile(t, trace), first); strings.Count(got, "prompt ") != 2 ||
		!strings.Contains(got, "prompt demo-builder\nprompt demo-lead\n") || strings.Contains(output.String(), "hergy reprompt") {
		t.Fatalf("unexpected apply operations: %s\n%s", got, &output)
	}
}

func TestRexScreenApplyAddsAndResends(t *testing.T) {
	for _, tc := range []struct {
		name, phase string
		steps       []string
		receipts    []string
	}{
		{
			"both confirmed", "done",
			[]string{"Started demo-builder and sent the bootstrap prompt", "started builder", "sent lead the prompt again"},
			[]string{"demo-builder", "demo-lead"},
		},
		{"missing startup receipt", "failed", []string{"sent lead the prompt again"}, []string{"demo-lead"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, root := prepareApplyWithNewMember(t)
			if tc.phase == "failed" {
				writeFile(t, filepath.Join(root, "no-receipt-demo-builder"), "")
			}
			trace := filepath.Join(root, "calls")
			before := readFile(t, trace)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			reader := NewReader(ReaderInput{Env: env, Context: ctx, Launches: &hqprogress.Store{}, Now: fixedOpsTime})
			defer reader.Close()
			launch, err := reader.ApplyMembers([]string{"demo-builder", "demo-lead"})
			if err != nil || launch.Action != display.ActionApply || launch.Phase != "starting" ||
				launch.Instance != "demo" || launch.Project != env.ProjectRoot {
				t.Fatalf("accepted screen apply = %+v, %v", launch, err)
			}
			done := waitForScreenApply(ctx, t, reader, launch.ID)
			if done.Phase != tc.phase || (tc.phase == "done" && done.Error != "") ||
				(tc.phase == "failed" && !strings.Contains(done.Error, "demo-builder")) {
				t.Fatalf("finished screen apply = %+v, want %s", done, tc.phase)
			}
			var steps []string
			for _, step := range done.Steps {
				if step.Kind == "member" {
					steps = append(steps, step.Text)
				}
			}
			if !slices.Equal(steps, tc.steps) {
				t.Fatalf("screen apply steps = %q, want %q", steps, tc.steps)
			}
			if calls := strings.TrimPrefix(readFile(t, trace), before); !strings.Contains(calls, "prompt demo-builder\nprompt demo-lead\n") {
				t.Fatalf("screen apply did not start builder before resending to lead: %s", calls)
			}
			var sent struct {
				Text string `json:"Text"`
			}
			if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, "last-prompt.json"))), &sent); err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(sent.Text, i18n.T("apply.preamble_lead")) {
				t.Fatalf("lead's resent prompt omitted the preamble: %q", sent.Text)
			}
			checkApplyHistory(t, env, tc.receipts...)
		})
	}
}

func waitForScreenApply(ctx context.Context, t *testing.T, reader *Reader, id string) hqprogress.Launch {
	t.Helper()
	for ctx.Err() == nil {
		state, found := reader.LaunchState(id)
		if !found {
			t.Fatalf("screen apply %s disappeared", id)
		}
		switch state.Phase {
		case "done", "failed", "cancelled":
			return state
		}
		runtime.Gosched()
	}
	t.Fatalf("screen apply %s did not finish: %v", id, ctx.Err())
	return hqprogress.Launch{}
}

func checkApplyHistory(t *testing.T, env environment.Env, want ...string) {
	t.Helper()
	log, err := launchlog.Open()
	if err != nil {
		t.Fatal(err)
	}
	records, err := log.Read()
	if err != nil || len(records) != 2 || records[0].Command != launchlog.CommandUp ||
		records[1].Command != launchlog.CommandApply || records[1].Instance != "demo" ||
		records[1].Project != env.ProjectRoot.String() {
		t.Fatalf("expected up followed by apply in the launch history of demo: %+v, %v", records, err)
	}
	var applied []string
	for member, receipt := range teamState(t, "demo").ReceiptsByName() {
		if receipt.Command == launchlog.CommandApply {
			applied = append(applied, member)
		}
	}
	slices.Sort(applied)
	if !slices.Equal(applied, want) {
		t.Fatalf("receipts written by apply = %v, want %v", applied, want)
	}
}

func TestRexRefreshRefusesMissingPanesAfterCheckingTeamTab(t *testing.T) {
	env, root := prepareApplyWithNewMember(t)
	teamYAML := filepath.Join(env.ProjectRoot.String(), ".hergy", "teams", "demo", "team.yaml")
	template := readFile(t, teamYAML)
	builder := "  - name: builder\n    role: builder\n    profile: added\n"
	withZulu := strings.Replace(template, builder, "  - name: zulu\n    role: builder\n    profile: added\n"+builder, 1)
	if withZulu == template {
		t.Fatal("fixture template has no builder")
	}
	writeFile(t, teamYAML, strings.Replace(withZulu, "  - lead -> builder\n", "  - lead -> builder\n  - builder -> zulu\n  - zulu -> lead\n", 1))
	trace := filepath.Join(root, "calls")
	before := readFile(t, trace)
	check := func(rule words.RuleID, subject string) {
		t.Helper()
		for _, dry := range []bool{false, true} {
			args := []string{"refresh", "--all", "--team", "demo", "--lang", "en"}
			if dry {
				args = append(args, "--dry")
			}
			out, stderr, code := run(args...)
			want := words.Errorf(rule, i18n.English, subject).Error()
			if code != 1 || out != "" || stderr != "error: "+want+"\n" || readFile(t, trace) != before {
				t.Fatalf("refresh dry=%t = %d, stdout %q, stderr %q, want %q with no Rex changes", dry, code, out, stderr, want)
			}
		}
	}
	check("refresh.no-pane", strings.Join([]string{"zulu", "builder"}, i18n.T("list.separator")))
	lead, _ := teamState(t, "demo").RexAttempt("demo-lead")
	writeFile(t, filepath.Join(root, lead.WindowID), "renamed-tab\n")
	check("refresh.no-team-pane", "demo-zulu")
}
