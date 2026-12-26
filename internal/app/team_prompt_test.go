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
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"golang.org/x/sys/unix"
)

func TestRexRepromptShowsCurrentRelationsWithoutChangingReceiptOrDrift(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	startRexTestTeam(t, serveEnv(t), "demo")
	t.Setenv("REX_BLOCK", testRexBlock)

	child := teamState(t, "demo")
	member := child.ReceiptsByName()["demo-lead"]
	reprompt := func(short string) string {
		t.Helper()
		mustRun(t, "reprompt", short, "--team", "demo")
		var sent struct {
			Text string `json:"Text"`
		}
		if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, "last-prompt.json"))), &sent); err != nil {
			t.Fatal(err)
		}
		return sent.Text
	}
	baseline := reprompt("lead")
	if baseline != member.Prompt {
		t.Fatal("unrelated team's prompt differs from its recorded body")
	}
	before := mustRun(t, "apply", "--team", "demo", "--dry")

	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	for _, alias := range []string{"studio", "design", "audit"} {
		if err := teststate.Write(teststate.Instance{Name: alias, Template: "demo", Project: f.proj}); err != nil {
			t.Fatal(err)
		}
	}
	parent, pair, subordinate := teamState(t, "studio").Run(), teamState(t, "design").Run(), teamState(t, "audit").Run()
	for _, rel := range []staffing.Relation{
		{Kind: staffing.ParentChild, A: parent, B: child.Run()},
		{Kind: staffing.Pair, A: child.Run(), B: pair},
		{Kind: staffing.ParentChild, A: child.Run(), B: subordinate},
	} {
		if err := store.Link(rel); err != nil {
			t.Fatal(err)
		}
	}
	sent := reprompt("lead")
	if !strings.HasSuffix(sent, baseline) || !strings.Contains(sent, "hergy tell @studio") ||
		!strings.Contains(sent, "hergy tell @design") || strings.Contains(sent, "hergy tell @audit") {
		t.Fatalf("reprompt did not preserve the original body and add the parent and pair: %s", sent)
	}
	if got := reprompt("builder"); got != child.ReceiptsByName()["demo-builder"].Prompt {
		t.Fatal("relation preamble changed a member without an edge to the human")
	}
	if got := teamState(t, "demo").ReceiptsByName()[member.Name].Prompt; got != member.Prompt {
		t.Fatal("relation preamble changed the prompt receipt")
	}
	if got := mustRun(t, "apply", "--team", "demo", "--dry"); got != before {
		t.Fatalf("relation changed apply drift: %q vs %q", got, before)
	}
	if err := store.Unlink(child.Run(), parent); err != nil {
		t.Fatal(err)
	}
	if sent := reprompt("lead"); strings.Contains(sent, "hergy tell @studio") || !strings.Contains(sent, "hergy tell @design") {
		t.Fatalf("reprompt did not reflect unlink: %s", sent)
	}
}

func TestRexReservedChildCanTellParentWhenFirstPromptIsSubmitted(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	in := rexIdentityStartInput(t)
	startRexTestTeam(t, in.Env, "studio")
	parent := teamState(t, "studio").Run()
	resolved, err := resolveStart(in)
	if err != nil {
		t.Fatal(err)
	}
	start, err := rexdriver.InSession(t.Context(), teststate.SecondLaunchSession)
	if err != nil {
		t.Fatal(err)
	}
	var sent bool
	in.Observe = func(event Event) {
		if event.Progress == nil || event.Progress.Stage != i18n.Tf("progress.stage.submitting", "demo-builder") {
			return
		}
		child := teamState(t, "demo")
		attempt, ok := child.RexAttempt("demo-lead")
		if !ok || !child.Staffing().Reserved() {
			t.Fatal("child lead was not placed in a reserved launch")
		}
		assertRexIdentityPrompt(t, root, attempt.BlockID, "hergy tell @studio")
		t.Setenv("REX_BLOCK", attempt.BlockID)
		out := mustRun(t, "tell", "@studio", "Startup result")
		if !strings.Contains(out, "Queued for @studio") {
			t.Fatalf("tell during startup = %q", out)
		}
		sent = true
	}
	launch := StartPlan{Resolved: resolved, Workspace: WorkspaceInfo{ID: teststate.SecondLaunchSession}, parent: parent}
	if err := bootHere(t.Context(), in, &Plan{Resolved: resolved}, launch, start); err != nil || !sent {
		t.Fatalf("startup tell ran=%t, startup error=%v", sent, err)
	}
}

func TestRexUnreadableRelationsKeepSingleTeamCommandsWorking(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	leader, err := unix.Getsid(0)
	if err != nil || leader <= 0 {
		t.Fatalf("test session leader = %d, %v", leader, err)
	}
	writeFile(t, filepath.Join(root, teststate.LaunchCaller+".process"), fmt.Sprintf(`{"child":{"pid":%d}}`, leader))
	t.Setenv("REX_BLOCK", teststate.LaunchCaller)
	rex := filepath.Join(root, "rex")
	writeFile(t, rex, strings.Replace(readFile(t, rex), "cat > last-prompt.json", `tee last-prompt.json > "$label.prompt.json"`, 1))

	relations := filepath.Join(os.Getenv("XDG_STATE_HOME"), "hergy", "relations.json")
	role := filepath.Join(f.proj, ".hergy", "roles", "lead.md")
	roleText := readFile(t, role)
	const broken = "{"
	const warning = "Could not read or update team instance relations"

	var baseline []string
	for _, damaged := range []bool{false, true} {
		t.Run(fmt.Sprintf("damaged=%t", damaged), func(t *testing.T) {
			writeFile(t, role, roleText)
			if damaged {
				writeFile(t, relations, broken)
			}
			command := func(args ...string) string {
				t.Helper()
				out, stderr, code := run(args...)
				wantWarnings := 0
				if damaged {
					wantWarnings = 1
				}
				if count := strings.Count(stderr, warning); code != 0 || count != wantWarnings {
					t.Fatalf("%v exit %d, got %d relationship warnings, want %d: %s", args, code, count, wantWarnings, stderr)
				}
				return out
			}
			prompt := func(member string) string {
				t.Helper()
				var sent struct {
					Text string `json:"Text"`
				}
				data := readFile(t, filepath.Join(root, "demo-"+member+".prompt.json"))
				if err := json.Unmarshal([]byte(data), &sent); err != nil {
					t.Fatal(err)
				}
				return sent.Text
			}
			command("up", "demo")
			got := []string{prompt("lead"), prompt("builder"), command("status", "demo", "--json")}
			command("refresh", "lead", "--team", "demo")
			got = append(got, prompt("lead"))
			command("reprompt", "lead", "--team", "demo")
			got = append(got, prompt("lead"))
			writeFile(t, role, roleText+"\nCheck the latest scope.\n")
			command("apply", "lead", "--team", "demo")
			got = append(got, prompt("lead"))
			command("down", "demo")
			if !damaged {
				baseline = got
			} else {
				if !slices.Equal(got, baseline) {
					t.Fatal("damaged relations changed status JSON or a submitted prompt")
				}
				if raw := readFile(t, relations); raw != broken {
					t.Fatalf("down rewrote the damaged relations: %q", raw)
				}
			}
		})
	}
}
