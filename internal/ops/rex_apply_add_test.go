package ops

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/ops/internal/launcher"
	"github.com/aq2bq/hergy/internal/ops/internal/launchlog"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/teststate"
)

func TestRexApplySendsAndStartsInOneOperation(t *testing.T) {
	t.Run("both confirmed", func(t *testing.T) { applyWithNewMember(t, true) })
	t.Run("missing startup receipt", func(t *testing.T) { applyWithNewMember(t, false) })
}

func applyWithNewMember(t *testing.T, confirmed bool) {
	t.Helper()
	f := newFixture(t)
	mustRun(t, "new", "demo")
	teamYAML := filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml")
	original := readFile(t, teamYAML)
	oneMember := strings.ReplaceAll(original, "  - name: builder\n    role: builder\n    profile: claude-default\n", "")
	oneMember = strings.ReplaceAll(oneMember, "  - lead -> builder\n", "")
	oneMember = strings.ReplaceAll(oneMember, "  - builder -> lead\n", "")
	if oneMember == original {
		t.Fatal("fixture definition has no builder to remove")
	}
	writeFile(t, teamYAML, oneMember)

	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	leadBefore := memberReceipts(teamState(t, "demo"))["demo-lead"]
	leadBlock := testDemoRexBlockID(t, "demo-lead")
	writeFile(t, teamYAML, strings.Replace(original, "role: builder\n    profile: claude-default", "role: builder\n    profile: added", 1))
	profile := filepath.Join(f.proj, ".hergy", "profiles.yaml")
	writeFile(t, profile, "version: 1\nprofiles:\n  claude-default:\n    kind: claude\n  added:\n    kind: claude\n    env: {MODE: new-pane}\n")
	role := filepath.Join(f.proj, ".hergy", "roles", "lead.md")
	writeFile(t, role, readFile(t, role)+"\n- Read the project outline.\n")

	in := ApplyInput{Env: env, Now: fixedOpsTime, Timeout: 2000, Dry: true,
		Selection: ApplySelectionInput{Policy: ContinueAvailable}}
	trace := filepath.Join(root, "calls")
	first := readFile(t, trace)
	dry, err := Apply(t.Context(), in)
	if err != nil || dry.FinalError != nil || len(dry.Selection.Selected) != 2 || readFile(t, trace) != first {
		t.Fatalf("dry apply = %+v, %v, calls %q", dry.Selection, err, readFile(t, trace))
	}
	lead := dry.Plan.Members["demo-lead"]
	builder := dry.Plan.Members["demo-builder"]
	if lead.How != ApplyResend || len(lead.Changes) == 0 || builder.How != ApplyStart || len(builder.Changes) != 0 {
		t.Fatalf("apply choices = %s (%d changes), %s (%d changes)", lead.How, len(lead.Changes), builder.How, len(builder.Changes))
	}

	writeFile(t, filepath.Join(root, testDemoRexBlockID(t, "demo-lead")+".status"), teststate.LaunchStatus("working"))
	partial, err := Apply(t.Context(), in)
	if err != nil || partial.FinalError == nil || len(partial.Selection.Selected) != 1 ||
		len(partial.Selection.Remaining) != 1 || partial.Plan.Members["demo-lead"].WhyNot == "" {
		t.Fatalf("dry apply with working lead = %+v, %v, %v", partial.Selection, partial.FinalError, err)
	}
	in.Selection = ApplySelectionInput{Policy: RequireWholeSelection, Names: []string{"demo-lead"}}
	if _, err := Apply(t.Context(), in); err == nil {
		t.Fatal("selection accepted the working lead")
	}
	writeFile(t, filepath.Join(root, testDemoRexBlockID(t, "demo-lead")+".status"), teststate.LaunchStatus("idle"))
	in.Selection = ApplySelectionInput{Policy: RequireWholeSelection, Names: []string{"demo-builder", "demo-lead", "demo-lead"}}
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
	receipts := memberReceipts(teamState(t, "demo"))
	leadReceipt, builderReceipt := receipts["demo-lead"], receipts["demo-builder"]
	if leadReceipt.Command != launchlog.CommandApply || !strings.Contains(leadReceipt.Prompt, "Read the project outline.") ||
		leadReceipt.Env != leadBefore.Env || testDemoRexBlockID(t, "demo-lead") != leadBlock {
		t.Fatal("apply did not resend to the existing lead in the original pane")
	}
	wantEnv := runningstate.EnvFingerprint(map[string]string{"MODE": "new-pane", "GY_ACTOR": "demo-builder"})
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
