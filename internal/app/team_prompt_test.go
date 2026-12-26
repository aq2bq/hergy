package app

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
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
