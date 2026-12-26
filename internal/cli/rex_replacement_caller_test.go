package cli

import (
	"path/filepath"
	"testing"

	"github.com/aq2bq/hergy/internal/app"
	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/staffing/startrequest"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

func TestRexRefreshAndApplyRefuseToReplaceTheCallingPane(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	template, err := name.ParseTemplateName("demo")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.StartInstance(t.Context(), app.StartInput{Env: serveEnv(t), Request: startrequest.Request{
		Template: template, Destination: place.ExistingRexSession(teststate.LaunchSession), Timeout: 2000,
	}}); err != nil {
		t.Fatal(err)
	}
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	team, err := name.ParseInstanceName("demo")
	if err != nil {
		t.Fatal(err)
	}
	state, exists, err := store.Read(team)
	lead, found := state.RexAttempt("demo-lead")
	if err != nil || !exists || !found || lead.BlockID == "" {
		t.Fatalf("lead registration = %+v, found %v, team %v, error %v", lead, found, exists, err)
	}
	t.Setenv("REX_BLOCK", lead.BlockID)

	// Give apply a configuration change that requires a replacement.
	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"),
		"version: 1\nprofiles:\n  claude-default:\n    kind: claude\n    args: [--model, opus]\n")
	writeFile(t, filepath.Join(root, "calls"), "")
	path := filepath.Join(f.state, "hergy", "teams", "demo.json")
	before := readFile(t, path)
	const refusal = "error: demo-lead runs in your own pane; a member cannot refresh itself. Run it from another pane, or as the human\n"
	const applyProgress = "stopped: checking demo-lead\n" +
		"  member: demo-lead (pane -, not started)\n" +
		"  member: demo-builder (pane -, not started)\n" +
		"note: existing panes/processes are kept. A failed request may already have taken effect.\n" +
		"note: inspect live state before retrying; bootstrap prompts are never retried automatically.\n"
	for _, tc := range []struct{ command, stderr string }{
		{"refresh", refusal},
		{"apply", refusal + applyProgress},
	} {
		t.Run(tc.command, func(t *testing.T) {
			out, stderr, code := run(tc.command, "lead", "--team", "demo")
			if code != 1 || out != "" || stderr != tc.stderr {
				t.Fatalf("%s exit %d, stdout %q, stderr %q", tc.command, code, out, stderr)
			}
			onlyCLIRexReads(t, root)
			if after := readFile(t, path); after != before {
				t.Fatal("refusal changed the registration")
			}
		})
	}
}
