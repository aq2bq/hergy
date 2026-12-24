package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRexApplyAfterARegisteredMembersPaneDisappears(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	lead, builder := cliBlock(1, "demo-lead", "idle"), cliBlock(2, "demo-builder", "idle")
	window := cliWindow(1, "demo", lead, builder)
	registerCLIRun(t, f.proj, "demo", "demo", window)
	placeCLIWindows(t, root, window)
	cliRexCaller(t, root)
	if err := os.Remove(filepath.Join(root, lead.ID)); err != nil {
		t.Fatal(err)
	}

	out, stderr, code := run("refresh", "lead", "--team", "demo")
	if code != 1 {
		t.Fatalf("refresh = %d, stdout %q, stderr %q", code, out, stderr)
	}
	wantCLIContains(t, stderr, "lead has no pane", "Use hergy apply to add it.")

	out, stderr, code = run("apply", "--dry", "--team", "demo")
	if code != 0 || stderr != "" {
		t.Fatalf("dry apply = %d, stdout %q, stderr %q", code, out, stderr)
	}
	wantCLIContains(t, out, "lead: start (in a new pane)")
	onlyCLIRexReads(t, root)

	out, stderr, code = run("apply", "lead", "--team", "demo")
	if code != 1 {
		t.Fatalf("apply = %d, stdout %q, stderr %q", code, out, stderr)
	}
	wantCLIContains(t, stderr, "team run changed")
	onlyCLIRexReads(t, root)
}
