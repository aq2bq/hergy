package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/ops/teststate"
	"golang.org/x/sys/unix"
)

func newCLIRex(t *testing.T) (*fixture, string) {
	t.Helper()
	f := newFixture(t)
	root := teststate.RexLaunch(t)
	f.cfg, f.state = os.Getenv("XDG_CONFIG_HOME"), os.Getenv("XDG_STATE_HOME")
	writeFile(t, filepath.Join(root, "calls"), "")
	return f, root
}

type cliRexBlock struct {
	ID, Label, State string
}

type cliRexWindow struct {
	ID, Label string
	Blocks    []cliRexBlock
}

func cliWindow(num int, label string, blocks ...cliRexBlock) cliRexWindow {
	return cliRexWindow{ID: fmt.Sprintf("window:01a27827-3a5c-74e5-a45d-%012d", 100+num), Label: label, Blocks: blocks}
}

func cliBlock(num int, label, state string) cliRexBlock {
	return cliRexBlock{ID: fmt.Sprintf("block:01a27827-3a5c-74e5-a45d-%012d", 100+num), Label: label, State: state}
}

func placeCLIWindows(t *testing.T, root string, windows ...cliRexWindow) {
	t.Helper()
	for _, window := range windows {
		writeFile(t, filepath.Join(root, window.ID), window.Label+"\n")
		for _, block := range window.Blocks {
			writeFile(t, filepath.Join(root, block.ID), block.Label+" "+window.ID+"\n")
			if block.State == "exited" {
				writeFile(t, filepath.Join(root, block.ID+".process"), `{"last_exit":{"exit_code":0}}`)
			} else if block.State != "" {
				writeFile(t, filepath.Join(root, block.ID+".status"), teststate.LaunchStatus(block.State))
			}
		}
	}
}

func registerCLIRun(t *testing.T, project, team, definition string, windows ...cliRexWindow) {
	t.Helper()
	registerCLIRunAt(t, project, team, definition, time.Unix(100, 0), windows...)
}

func registerCLIRunAt(t *testing.T, project, team, definition string, at time.Time, windows ...cliRexWindow) {
	t.Helper()
	if err := teststate.Write(teststate.Team{Name: team, Definition: definition, Project: project,
		WorkspaceID: teststate.LaunchSession, WorkspaceLabel: "fixture", StartedAt: at}); err != nil {
		t.Fatal(err)
	}
	for _, window := range windows {
		for _, block := range window.Blocks {
			if err := teststate.PlaceRex(team, block.Label, agentkind.FromProfile("claude"), window.ID, block.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func onlyCLIRexReads(t *testing.T, root string) {
	t.Helper()
	if trace := readFile(t, filepath.Join(root, "calls")); trace != "" {
		t.Errorf("Rex mutation in a read-only command: %s", trace)
	}
}

func wantCLIContains(t *testing.T, output string, values ...string) {
	t.Helper()
	for _, value := range values {
		if !strings.Contains(output, value) {
			t.Errorf("output missing %q:\n%s", value, output)
		}
	}
}

func cliRexCaller(t *testing.T, root string) {
	t.Helper()
	caller := cliBlock(999, "caller", "")
	pid, err := unix.Getsid(0)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, caller.ID+".process"), fmt.Sprintf(`{"child":{"pid":%d}}`, pid))
	t.Setenv("REX_BLOCK", caller.ID)
}
