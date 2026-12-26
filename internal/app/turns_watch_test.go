package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/settings"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/rexclient/rexid"

	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func humanNodeID() settings.NodeID { return settings.Human{}.ID() }
func memberNodeID(name string) settings.NodeID {
	return settings.NodeID{Kind: settings.KindMember, Name: name}
}

// starterGraph is hergy new's shape: human -> lead, lead -> builder,
// builder -> lead, lead -> human.
func starterGraph() *settings.Graph {
	e := func(a, b settings.NodeID) settings.Edge { return settings.Edge{From: a, To: b} }
	return settings.NewGraph([]settings.MemberNode{{Name: fixtureMemberName("lead")}, {Name: fixtureMemberName("builder")}}, nil, []settings.Edge{
		e(humanNodeID(), memberNodeID("lead")), e(memberNodeID("lead"), memberNodeID("builder")),
		e(memberNodeID("builder"), memberNodeID("lead")), e(memberNodeID("lead"), humanNodeID()),
	})
}

type turnsFixture struct {
	w        *turnWatcher
	out, scr *bytes.Buffer
	agents   []staffingrex.Agent
	now      time.Time
}

func newTurnsFixture(t *testing.T) *turnsFixture {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	inJapanese(t)
	f := &turnsFixture{out: &bytes.Buffer{}, scr: &bytes.Buffer{}, now: time.Date(2026, 11, 6, 21, 20, 0, 0, time.UTC)}
	dir := t.TempDir()
	f.w = newTurnWatcher(fixtureDemoTeam(), starterGraph(), nil, filepath.Join(dir, "demo.json"), f.out)
	f.w.band = newTurnBand(f.w.team.String(), func() int { return 120 }, f.scr)
	f.w.tells = turnfile.TellDir(dir, "demo")
	f.w.signals = turnfile.SignalDir(dir, "demo")
	f.w.read = func() ([]staffingrex.InstanceTab, []staffingrex.Agent, bool, error) {
		tabs := []staffingrex.InstanceTab{{ID: "t1", Label: fixtureSeen("demo"), Agents: fixtureSeenList([]string{"demo-lead", "demo-builder"})}}
		return tabs, f.agents, true, nil
	}
	f.w.clock = func() time.Time { return f.now }
	if err := f.w.load(); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *turnsFixture) register(t *testing.T) staffingfile.RexAttempt {
	t.Helper()
	return f.registerKind(t, "codex", true)
}

func (f *turnsFixture) registerKind(t *testing.T, kind string, placeBuilder bool) staffingfile.RexAttempt {
	t.Helper()
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	project := projectPath(t.TempDir())
	gen, err := store.Begin(f.w.team, staffingfile.LaunchInputs{Template: fixtureTemplateName(), Project: project, TeamYAML: project,
		Workspace: staffingfile.Workspace{ID: "session:01a27827-3a32-7de2-8311-7bab3356b0bd"}})
	if err != nil {
		t.Fatal(err)
	}
	f.w.generation = gen
	a, err := store.NewRexAttempt(f.w.team, gen, "demo-lead", agentkind.FromProfile(kind))
	if err != nil {
		t.Fatal(err)
	}
	window, _ := rexid.ParseWindow("window:01a27827-3a5c-74e5-a45d-90b85942a5e0")
	block, _ := rexid.ParseBlock("block:01a27827-3a33-7c5c-b1d2-efc82d98023c")
	if err := store.PlaceRexAttempt(f.w.team, gen, a, window, block); err != nil {
		t.Fatal(err)
	}
	a.BlockID = block.String()
	builder, err := store.NewRexAttempt(f.w.team, gen, "demo-builder", agentkind.FromProfile("codex"))
	if err != nil {
		t.Fatal(err)
	}
	if !placeBuilder {
		return a
	}
	builderPane, _ := rexid.ParseBlock("block:01a27827-3a33-7c5c-b1d2-efc82d98023d")
	if err := store.PlaceRexAttempt(f.w.team, gen, builder, window, builderPane); err != nil {
		t.Fatal(err)
	}
	return a
}

func (f *turnsFixture) set(name, status string, seq int) {
	for i := range f.agents {
		if f.agents[i].Name.String() == name {
			f.agents[i].Status, f.agents[i].Seq = status, seq
			return
		}
	}
	f.agents = append(f.agents, staffingrex.Agent{Name: fixtureSeen(name), Status: status, Seq: seq, TabID: "t1"})
}

func (f *turnsFixture) tell(t *testing.T, to string) {
	const from = "lead"
	t.Helper()
	if err := turnfile.WriteTell(f.w.tells, turnfile.Tell{From: from, To: to, At: f.now}); err != nil {
		t.Fatal(err)
	}
}

func TestWatcherReportsTurnStateWriteFailure(t *testing.T) {
	f := newTurnsFixture(t)
	f.register(t)
	f.set("demo-lead", "working", 1)
	// A directory at the destination makes the final atomic rename fail.
	if err := os.Mkdir(f.w.watch.Path, 0o700); err != nil {
		t.Fatal(err)
	}
	f.w.tick()
	if got := f.out.String(); !strings.Contains(got, "the turn's state cannot be written:") {
		t.Fatalf("watcher log = %q, want the turn state write diagnostic", got)
	}
}

// takeFixtureSignals inspects the hook files without requiring a registered launch.
func takeFixtureSignals(dir string) ([]turnfile.Signal, error) {
	return turnfile.TakeReadySignals(dir, nil)
}
