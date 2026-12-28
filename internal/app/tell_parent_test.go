package app

import (
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/statefile"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func TestRexTellHumanRequiresDirectInputOnlyWithParent(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "studio")
	parent := teamState(t, "studio")
	in := rexIdentityStartInput(t)
	in.Parent, in.Destination = parent.Name(), place.ExistingRexSession(teststate.SecondLaunchSession)
	if _, err := StartInstance(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	child := teamState(t, "demo")
	part := child.Staffing().Participations()[0]
	t.Setenv("REX_BLOCK", string(part.Agent.Pane))
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	relation := func(kind staffing.RelationKind) {
		t.Helper()
		if err := store.Link(staffing.Relation{Kind: kind, A: parent.Run(), B: child.Run()}); err != nil {
			t.Fatal(err)
		}
	}
	tell := func(to string, dry bool) (string, string, int) {
		t.Helper()
		args := []string{"tell", to}
		if dry {
			args = append(args, "--team", "demo", "--dry")
		}
		return run(args...)
	}
	for _, to := range []string{"human", "人間", "outside"} {
		for _, dry := range []bool{false, true} {
			if _, stderr, code := tell(to, dry); code == 0 || !strings.Contains(stderr, `hergy tell @studio "<text>"`) ||
				!strings.Contains(stderr, "directly") {
				t.Errorf("tell %s dry=%t: exit %d, stderr %q", to, dry, code, stderr)
			}
		}
	}

	dir, err := statefile.DefaultDir()
	if err != nil {
		t.Fatal(err)
	}
	checkpoint := turnfile.Path(dir, "demo")
	writeDirectInput := func(launch staffing.LaunchRef, agent staffing.Participation) {
		t.Helper()
		instance := turntaking.NewInstance(launch)
		at := time.Now().Add(-time.Second)
		instance.SetParticipations([]staffing.Participation{agent}, at)
		before := turntaking.PaneReading{Agent: agent.Agent, Readiness: turntaking.Idle}
		after := turntaking.PaneReading{Agent: agent.Agent, Readiness: turntaking.Working}
		effects := instance.ReadPanes(turntaking.PaneReadings{
			At: at, Before: []turntaking.PaneReading{before}, Now: []turntaking.PaneReading{after},
		})
		if len(effects) != 1 || !effects[0].OutsideStart {
			t.Fatalf("direct input fixture = %+v", effects)
		}
		if err := turnfile.Write(checkpoint, "demo", instance); err != nil {
			t.Fatal(err)
		}
	}
	old := part
	old.Member.Launch = "previous-run"
	old.Agent.Member = old.Member
	writeDirectInput(old.Member.Launch, old)
	if _, stderr, code := tell("human", true); code == 0 || !strings.Contains(stderr, "@studio") {
		t.Errorf("tell with a previous launch's checkpoint: exit %d, stderr %q", code, stderr)
	}
	writeFile(t, checkpoint, "{")
	if _, stderr, code := tell("human", true); code == 0 || !strings.Contains(stderr, "@studio") {
		t.Errorf("tell with unreadable checkpoint: exit %d, stderr %q", code, stderr)
	}
	writeDirectInput(child.Generation(), part)
	for _, dry := range []bool{true, false} {
		if _, stderr, code := tell("人間", dry); code != 0 {
			t.Errorf("tell after direct input dry=%t: exit %d, stderr %q", dry, code, stderr)
		}
	}
	relationsPath := store.RelationsPath()
	relations := readFile(t, relationsPath)
	writeFile(t, relationsPath, "{")
	for _, dry := range []bool{false, true} {
		if _, stderr, code := tell("human", dry); code == 0 || !strings.Contains(stderr, "relations.json") {
			t.Errorf("tell with corrupt relations dry=%t: exit %d, stderr %q", dry, code, stderr)
		}
	}
	writeFile(t, relationsPath, relations)

	notes, err := turnfile.TakeTells(turnfile.TellDir(dir, "demo"))
	if err != nil || len(notes) != 1 || notes[0].To != "human" {
		t.Fatalf("accepted human tell notes = %v, %v", notes, err)
	}
	writeDirectInput(old.Member.Launch, old)
	if err := store.Unlink(parent.Run(), child.Run()); err != nil {
		t.Fatal(err)
	}
	if _, stderr, code := tell("human", false); code != 0 {
		t.Errorf("tell without a parent: exit %d, stderr %q", code, stderr)
	}
	relation(staffing.Pair)
	if _, stderr, code := tell("human", false); code != 0 {
		t.Errorf("tell with a pair only: exit %d, stderr %q", code, stderr)
	}
}
