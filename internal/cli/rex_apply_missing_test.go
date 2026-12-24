package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/aq2bq/hergy/internal/app/teststate"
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
	if code != 0 || stderr != "" {
		t.Fatalf("apply = %d, stdout %q, stderr %q", code, out, stderr)
	}
	wantCLIContains(t, out, "demo-lead")
	trace := readFile(t, filepath.Join(root, "calls"))
	wantCLIContains(t, trace, "run demo-lead "+window.ID+" "+builder.ID, "prompt demo-lead")
	if _, err := os.Stat(filepath.Join(root, builder.ID)); err != nil {
		t.Fatalf("apply changed the builder's pane: %v", err)
	}
}

func TestRexApplyRefusesWhenTheRegisteredPaneIsVisibleElsewhereOrUnreadable(t *testing.T) {
	for _, read := range []string{"moved", "unreadable"} {
		t.Run(read, func(t *testing.T) {
			f, root := newCLIRex(t)
			mustRun(t, "new", "demo")
			lead := cliBlock(1, "demo-lead", "idle")
			builder := cliBlock(2, "demo-builder", "idle")
			window := cliWindow(1, "demo", lead, builder)
			registerCLIRun(t, f.proj, "demo", "demo", window)
			placeCLIWindows(t, root, window)
			cliRexCaller(t, root)
			want := "team run changed"
			if read == "moved" {
				moved := cliWindow(2, "another workspace", lead)
				writeFile(t, filepath.Join(root, "session."+moved.ID), teststate.SecondLaunchSession+"\n")
				placeCLIWindows(t, root, moved)
			} else {
				if err := os.Remove(filepath.Join(root, lead.ID)); err != nil {
					t.Fatal(err)
				}
				writeFile(t, filepath.Join(root, "fail-resolve"), lead.ID+"\n")
				want = "target.resolve"
			}
			path := filepath.Join(f.state, "hergy", "teams", "demo.json")
			before := readFile(t, path)
			out, stderr, code := run("apply", "lead", "--team", "demo")
			if code != 1 {
				t.Fatalf("apply = %d, stdout %q, stderr %q", code, out, stderr)
			}
			wantCLIContains(t, stderr, want)
			onlyCLIRexReads(t, root)
			if after := readFile(t, path); after != before {
				t.Fatal("refused apply changed the registration")
			}
		})
	}
}
