package ops

import (
	"errors"
	"os"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/ops/internal/host"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
)

func TestTerminalBoundAtLaunch(t *testing.T) {
	store := runningstate.At(t.TempDir())
	team, _ := name.ParseTeamName("demo")
	def, _ := name.ParseDefinitionName("demo")
	project, err := place.NewProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	facts := runningstate.Launch{Project: project, TeamYAML: project, Definition: def, Workspace: runningstate.Workspace{ID: "session:01a27827-3a32-7de2-8311-7bab3356b0bd"}}
	in := StartInput{Workspace: WorkspaceInput{Current: true}, ManagedPane: true, RequirePane: true}
	t.Setenv("HERDR_PANE_ID", "p1")
	t.Setenv("REX_BLOCK", "block:01a27827-3a33-7c5c-b1d2-efc82d98023c")
	for _, wantRex := range []bool{true, false} {
		start, err := terminalForUp(t.Context(), in)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := start.Reads().(interface{ CloseTab(string) error }); ok {
			t.Fatal("a boot driver cannot be a running Rex team")
		}
		_, gen, err := start.Begin(store, team, facts, runningstate.Generation{})
		if err != nil {
			t.Fatal(err)
		}
		if wantRex {
			if err := os.Unsetenv("REX_BLOCK"); err != nil {
				t.Fatal(err)
			}
		} else {
			t.Setenv("REX_BLOCK", "block:other")
		}
		run, exists, err := store.Read(team)
		if !exists || err != nil {
			t.Fatalf("read run: %t, %v", exists, err)
		}
		bound, err := terminalForRun(t.Context(), run, nil)
		if err != nil {
			t.Fatal(err)
		}
		_, isRex := bound.(host.RexTeam)
		_, isHerdr := bound.(*host.HerdrTeam)
		if isRex != wantRex || isHerdr == wantRex || bound.State().Generation() != gen {
			t.Fatalf("wrong binding %T for generation %s", bound, gen.String())
		}
		if isRex {
			if id, err := bound.Driver().CurrentWorkspace(); err != nil || id != "session:01a27827-3a32-7de2-8311-7bab3356b0bd" {
				t.Fatalf("lost stored session: %q, %v", id, err)
			}
		}
		if err := store.EndGeneration(team, gen); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := terminalForRun(t.Context(), runningstate.State{}, nil); !errors.Is(err, host.ErrUnbound) {
		t.Fatalf("missing record: %v", err)
	}
}
