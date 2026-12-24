package ops

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/team"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
	"github.com/aq2bq/hergy/internal/ops/internal/turns"
)

func humanNodeID() definition.NodeID { return definition.Human{}.ID() }
func memberNodeID(name string) definition.NodeID {
	return definition.NodeID{Kind: definition.KindMember, Name: name}
}

// starterGraph is hergy new's shape: human -> lead, lead -> builder,
// builder -> lead, lead -> human.
func starterGraph() *definition.Graph {
	e := func(a, b definition.NodeID) definition.Edge { return definition.Edge{From: a, To: b} }
	return definition.NewGraph([]definition.MemberNode{{Name: fixtureMemberName("lead")}, {Name: fixtureMemberName("builder")}}, nil, []definition.Edge{
		e(humanNodeID(), memberNodeID("lead")), e(memberNodeID("lead"), memberNodeID("builder")),
		e(memberNodeID("builder"), memberNodeID("lead")), e(memberNodeID("lead"), humanNodeID()),
	})
}

type turnsFixture struct {
	w        *turnWatcher
	out, scr *bytes.Buffer
	agents   []terminal.Agent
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
	f.w.screen = &screen{out: f.scr}
	f.w.band.width = func() int { return 120 }
	f.w.tells = turns.TellDir(dir, "demo")
	f.w.signals = turns.SignalDir(dir, "demo")
	f.w.read = func() ([]team.Tab, []terminal.Agent, bool, error) {
		tabs := []team.Tab{{ID: "t1", Label: fixtureSeen("demo"), Agents: fixtureSeenList([]string{"demo-lead", "demo-builder"})}}
		return tabs, f.agents, true, nil
	}
	f.w.clock = func() time.Time { return f.now }
	if err := f.w.load(); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *turnsFixture) register(t *testing.T) runningstate.RexAttempt {
	t.Helper()
	return f.registerKind(t, "codex")
}

func (f *turnsFixture) registerKind(t *testing.T, kind string) runningstate.RexAttempt {
	t.Helper()
	store, err := runningstate.Open()
	if err != nil {
		t.Fatal(err)
	}
	project := projectPath(t.TempDir())
	gen, err := store.Begin(f.w.team, runningstate.Launch{Definition: fixtureDefinitionName(), Project: project, TeamYAML: project,
		Workspace: runningstate.Workspace{ID: "session:01a27827-3a32-7de2-8311-7bab3356b0bd"}})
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
	return a
}

func (f *turnsFixture) set(name, status string, seq int) {
	for i := range f.agents {
		if f.agents[i].Name.String() == name {
			f.agents[i].Status, f.agents[i].Seq = status, seq
			return
		}
	}
	f.agents = append(f.agents, terminal.Agent{Name: fixtureSeen(name), Status: status, Seq: seq, TabID: "t1"})
}

func (f *turnsFixture) tell(t *testing.T, to string) {
	const from = "lead"
	t.Helper()
	if err := turns.WriteTell(f.w.tells, turns.Tell{From: from, To: to, At: f.now}); err != nil {
		t.Fatal(err)
	}
}

func TestWatcherReportsTurnStateWriteFailure(t *testing.T) {
	f := newTurnsFixture(t)
	f.register(t)
	f.set("demo-lead", "working", 1)
	// A directory at the destination makes the final atomic rename fail.
	if err := os.Mkdir(f.w.path, 0o700); err != nil {
		t.Fatal(err)
	}
	f.w.tick()
	if got := f.out.String(); !strings.Contains(got, "the turn's state cannot be written:") {
		t.Fatalf("watcher log = %q, want the turn state write diagnostic", got)
	}
}
