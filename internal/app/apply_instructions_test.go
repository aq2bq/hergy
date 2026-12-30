package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/launcher"
	"github.com/aq2bq/hergy/internal/staffing/startrequest"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

func TestRexApplyUpdatesInstalledInstructions(t *testing.T) {
	for _, tc := range []struct {
		name, kind, app, args, resumeFlag, fileGlob string
		unconfirmed                                 bool
	}{
		{kind: "claude", app: "claude-code", resumeFlag: "--resume"},
		{kind: "codex", app: "codex", resumeFlag: "resume"},
		{kind: "agy", app: "antigravity", fileGlob: "rex-agy/*/workspace/AGENTS.md"},
		{kind: "opencode", app: "opencode", args: "    args: [--standalone]\n", fileGlob: "rex-opencode/*/instructions.md"},
		{name: "claude-after-reprompt", kind: "claude", app: "claude-code", resumeFlag: "--resume", unconfirmed: true},
		{name: "agy-after-reprompt", kind: "agy", app: "antigravity", fileGlob: "rex-agy/*/workspace/AGENTS.md", unconfirmed: true},
	} {
		name := tc.name
		if name == "" {
			name = tc.kind
		}
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			mustRun(t, "new", "demo")
			root := teststate.RexLaunch(t)
			t.Setenv("CODEX_HOME", filepath.Join(f.state, "codex-fixture"))
			t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(f.state, "claude-fixture"))
			writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"),
				"version: 1\nprofiles:\n  claude-default:\n    kind: "+tc.kind+"\n"+tc.args)
			for _, label := range []string{"demo-lead", "demo-builder"} {
				writeFile(t, filepath.Join(root, "start-process."+label),
					fmt.Sprintf(`{"foreground":{"pid":31,"name":%q,"argv0":%q}}`, tc.kind, tc.kind))
				writeFile(t, filepath.Join(root, "start-status."+label),
					fmt.Sprintf(`{"records":[{"app":%q,"state":"idle","updated_at":"2026-01-01T00:00:00Z","owner":{"pid":31,"name":%q}}]}`, tc.app, tc.kind))
				if tc.kind == "opencode" {
					writeFile(t, filepath.Join(root, "start-screen."+label), "  ┃ fixture-model\n  ╹▀\n")
				}
			}
			env := serveEnv(t)
			if tc.unconfirmed {
				marker := filepath.Join(root, "no-receipt-demo-lead")
				writeFile(t, marker, "")
				_, err := StartInstance(t.Context(), StartInput{Env: env, Now: fixedOpsTime,
					Request: startrequest.Request{Template: fixtureTemplateName(), Timeout: 2000,
						Destination: place.ExistingRexSession(teststate.LaunchSession)}})
				if !launcher.IsUndelivered(err) {
					t.Fatalf("expected an unconfirmed bootstrap, got %v", err)
				}
				if _, received := teamState(t, "demo").ReceiptsByName()["demo-lead"]; received {
					t.Fatal("unconfirmed bootstrap appeared in confirmed receipts")
				}
				if err := os.Remove(marker); err != nil {
					t.Fatal(err)
				}
				t.Setenv("REX_BLOCK", teststate.LaunchCaller)
				mustRun(t, "reprompt", "lead", "--team", "demo")
			} else {
				startRexTestTeam(t, env, "demo")
				t.Setenv("REX_BLOCK", teststate.LaunchCaller)
			}
			before := teamState(t, "demo")
			old := requireRexIdentityAttempt(t, before, "demo-lead")
			role := filepath.Join(f.proj, ".hergy", "roles", "lead.md")
			const edited = "Check the new system rule."
			writeFile(t, role, readFile(t, role)+"\n"+edited+"\n")
			if tc.kind == "claude" {
				mustRun(t, "reprompt", "lead", "--team", "demo")
				oldReceipt := before.ReceiptsByName()["demo-lead"]
				afterChat := teamState(t, "demo").ReceiptsByName()["demo-lead"]
				if afterChat.Prompt != oldReceipt.Prompt || afterChat.SystemBody != oldReceipt.SystemBody {
					t.Fatal("chat resend changed the installed instruction baseline")
				}
			}

			var file string
			if tc.resumeFlag != "" {
				dry, stderr, _ := run("apply", "lead", "--team", "demo", "--dry")
				if !strings.Contains(dry+stderr, "could not verify") || !strings.Contains(dry+stderr, "hergy refresh") {
					t.Fatalf("missing conversation was not explained: %s %s", dry, stderr)
				}
				saveApplyTestConversation(t, before, old, tc.kind)
			} else {
				file = systemFileFor(t, tc.fileGlob, "demo-lead")
			}
			checkApplyTestPlan(t, tc.resumeFlag != "")
			touch := filepath.Join(root, "last-prompt.json")
			promptBefore := readFile(t, touch)
			mustRun(t, "apply", "lead", "--team", "demo")
			after := teamState(t, "demo")
			replaced := requireRexIdentityAttempt(t, after, "demo-lead")
			receipt := after.ReceiptsByName()["demo-lead"]
			if !strings.Contains(receipt.Prompt, edited) || !strings.Contains(receipt.SystemBody, edited) {
				t.Fatal("apply did not update both the comparison and installed instruction bodies")
			}
			if file != "" {
				if old.ID != replaced.ID || readFile(t, touch) != promptBefore || !strings.Contains(readFile(t, file), edited) {
					t.Fatal("file delivery did not update the running agent without a chat message")
				}
			} else {
				assertResumedInstructionApply(t, root, tc.resumeFlag, old, replaced)
				preamble := string(i18n.Handed("apply.preamble_lead")) + "\n\n- " +
					string(i18n.Handedf("delivery.document_changed", "lead.md")) + "\n\n" +
					string(i18n.Handed("apply.preamble_close")) + "\n\n"
				if got := lastApplyChat(t, touch); got != preamble+receipt.SystemBody || strings.Contains(receipt.Prompt, preamble) {
					t.Fatalf("resumed member chat should contain the change preamble followed by the recorded system body; got %q", strings.SplitN(got, "\n", 2)[0])
				}
			}
			if out := mustRun(t, "apply", "--team", "demo", "--dry"); !strings.Contains(out, "no change to apply") {
				t.Fatalf("apply still reports drift after completing the update: %s", out)
			}
		})
	}
}

const applyTestID = "11111111-1111-4111-8111-111111111111"

func saveApplyTestConversation(t *testing.T, run staffingfile.Reading, attempt staffingfile.RexAttempt, kind string) {
	t.Helper()
	dir, filename := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "fixture"), applyTestID+".jsonl"
	if kind == "codex" {
		dir, filename = filepath.Join(os.Getenv("CODEX_HOME"), "sessions"), "rollout-fixture-"+applyTestID+".jsonl"
	}
	writeFile(t, filepath.Join(dir, filename), "")
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	block, err := rexid.ParseBlock(attempt.BlockID)
	if err != nil {
		t.Fatal(err)
	}
	if changed, err := store.ObserveRexTurn(run.Name(), run.Generation().String(), attempt.Label, attempt.ID, kind, block, applyTestID); err != nil || !changed {
		t.Fatalf("register test conversation: %t, %v", changed, err)
	}
}

func systemFileFor(t *testing.T, glob, member string) string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(os.Getenv("XDG_STATE_HOME"), "hergy", glob))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		if strings.Contains(readFile(t, path), "You are "+member) {
			return path
		}
	}
	t.Fatal("no private instruction file for the member")
	return ""
}

func checkApplyTestPlan(t *testing.T, restart bool) {
	t.Helper()
	out := mustRun(t, "apply", "lead", "--team", "demo", "--dry", "--json")
	var plan struct {
		Teams []struct {
			Members []struct {
				How                   string `json:"how"`
				ConversationLost      bool   `json:"conversation_lost"`
				ConversationPreserved bool   `json:"conversation_preserved"`
			} `json:"members"`
		} `json:"teams"`
	}
	if err := json.Unmarshal([]byte(out), &plan); err != nil || len(plan.Teams) != 1 || len(plan.Teams[0].Members) != 1 {
		t.Fatalf("bad apply plan: %s: %v", out, err)
	}
	expected := "rewrite_instructions"
	if restart {
		expected = "resume_with_instructions"
	}
	row := plan.Teams[0].Members[0]
	if row.How != expected || row.ConversationLost || !row.ConversationPreserved {
		t.Fatalf("unexpected plan: %+v", row)
	}
}

func assertResumedInstructionApply(t *testing.T, root, flag string, old, next staffingfile.RexAttempt) {
	t.Helper()
	args := strings.Split(readFile(t, filepath.Join(root, next.BlockID+".argv")), "\x00")
	index := slices.Index(args, flag)
	if old.ID == next.ID || next.SessionID != applyTestID || index < 0 || args[index+1] != applyTestID {
		t.Fatal("apply did not replace the agent in the same conversation")
	}
}

func lastApplyChat(t *testing.T, promptFile string) string {
	t.Helper()
	var prompt struct {
		Text string `json:"Text"`
	}
	if err := json.Unmarshal([]byte(readFile(t, promptFile)), &prompt); err != nil {
		t.Fatal(err)
	}
	return prompt.Text
}

func TestRexApplyStartsFreshConversationWithoutResendPreamble(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	startRexTestTeam(t, serveEnv(t), "demo")
	t.Setenv("REX_BLOCK", teststate.LaunchCaller)
	before := requireRexIdentityAttempt(t, teamState(t, "demo"), "demo-lead")
	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"),
		"version: 1\nprofiles:\n  claude-default:\n    kind: claude\n    args: [--model, changed]\n")
	role := filepath.Join(f.proj, ".hergy", "roles", "lead.md")
	const edited = "Follow the updated role in the fresh conversation."
	writeFile(t, role, readFile(t, role)+"\n"+edited+"\n")
	mustRun(t, "apply", "lead", "--team", "demo")
	after := teamState(t, "demo")
	next := requireRexIdentityAttempt(t, after, "demo-lead")
	if next.ID == before.ID || next.SessionID != "" || !strings.Contains(after.ReceiptsByName()["demo-lead"].SystemBody, edited) {
		t.Fatal("apply did not install the updated body in a new invocation")
	}
	if got, want := lastApplyChat(t, filepath.Join(root, "last-prompt.json")), string(i18n.Handed("instructions.startup")); got != want {
		t.Fatalf("fresh conversation chat = %q, want %q", got, want)
	}
}
