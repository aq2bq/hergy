package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRexDownFromItsOwnPaneClosesTheCallerLast(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	lead, builder := cliBlock(1, "demo-lead", "idle"), cliBlock(2, "demo-builder", "idle")
	window := cliWindow(1, "demo", lead, builder)
	registerCLIRun(t, f.proj, "demo", "demo", window)
	placeCLIWindows(t, root, window)
	t.Setenv("REX_BLOCK", lead.ID)

	out := mustRun(t, "down", "demo")
	wantCLIContains(t, out, "closed: 2")
	wantLines(t, readFile(t, filepath.Join(root, "calls")), "close "+builder.ID, "close "+lead.ID)
	if _, err := os.Stat(filepath.Join(f.state, "hergy", "teams", "demo.json")); !os.IsNotExist(err) {
		t.Fatalf("down returned but left the registration: %v", err)
	}
}

func TestRexUpCanReplaceRegistrationWhenItsPanesAreGone(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	window := cliWindow(1, "demo", cliBlock(1, "demo-lead", "idle"))
	registerCLIRun(t, f.proj, "demo", "demo", window)
	// Rex may close the pane running down before it gets to delete the state file.
	cliRexCaller(t, root)
	out := mustRun(t, "up", "demo")
	wantCLIContains(t, out, "booted:")
}
