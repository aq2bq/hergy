package ops

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/aq2bq/hergy/internal/i18n"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/ops/internal/host"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/words"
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
	sid, err := unix.Getsid(0)
	if err != nil {
		t.Fatal(err)
	}
	fakeRexCaller(t, sid)
	in := StartInput{Workspace: WorkspaceInput{Current: true}, RequirePane: true,
		Port: callerPanePort{t: t, shell: sid}}
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	t.Setenv("REX_BLOCK", testRexBlock)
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
			in.ManagedPane = true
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

func TestTerminalForUpUsesTheCallersPTY(t *testing.T) {
	sid, err := unix.Getsid(0)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                 string
		herdrShell, rexChild int
		wantRex, wantUnbound bool
	}{
		{name: "herdr inside Rex", herdrShell: sid, rexChild: sid + 1},
		{name: "Rex inside herdr", herdrShell: sid + 1, rexChild: sid, wantRex: true},
		{name: "stale identities", herdrShell: sid + 1, rexChild: sid + 2, wantUnbound: true},
		{name: "missing pids", wantUnbound: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fakeRexCaller(t, tc.rexChild)
			t.Setenv("REX_BLOCK", testRexBlock)
			t.Setenv("HERDR_PANE_ID", "w1:p1")
			in := StartInput{Workspace: WorkspaceInput{Current: true}, ManagedPane: true, RequirePane: true,
				Port: callerPanePort{t: t, shell: tc.herdrShell}}
			start, err := terminalForUp(t.Context(), in)
			if tc.wantUnbound {
				if want := words.Errorf("runtime.managed-pane", i18n.English).Error(); err == nil || err.Error() != want {
					t.Fatalf("unverified caller: got %v, want %q", err, want)
				}
				return
			}
			if err != nil || start.IsRex() != tc.wantRex {
				t.Fatalf("IsRex = %t, err = %v; want IsRex = %t", start.IsRex(), err, tc.wantRex)
			}
		})
	}
}

const (
	testRexSession = "session:01a27827-3a32-7de2-8311-7bab3356b0bd"
	testRexBlock   = "block:01a27827-3a33-7c5c-b1d2-efc82d98023c"
)

type callerPanePort struct {
	Port
	t     *testing.T
	shell int
}

func (p callerPanePort) JSON(args ...string) (map[string]any, error) {
	p.t.Helper()
	if !slices.Equal(args, []string{"pane", "process-info", "--pane", "w1:p1"}) {
		p.t.Fatalf("unexpected herdr request %q", args)
	}
	return map[string]any{"process_info": map[string]any{
		"shell_pid": p.shell, "foreground_process_group_id": p.shell + 7,
	}}, nil
}

func fakeRexCaller(t *testing.T, child int) {
	t.Helper()
	dir := t.TempDir()
	script := fmt.Sprintf(`#!/bin/sh
shift 2 # autostart and color flags
case "$*" in
  "api call target.resolve -")
    echo '{"results":[{"status":"resolved","target":{"session_id":"%s"}}]}'
    ;;
  "block call -s %s -b %s process")
    echo '{"child":{"pid":%d},"foreground":{"pid":%d},"last_exit":null}'
    ;;
  *) exit 9 ;;
esac
`, testRexSession, testRexSession, testRexBlock, child, child+19)
	if err := os.WriteFile(filepath.Join(dir, "rex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REX_BIN_DIR", dir)
}
