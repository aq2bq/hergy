package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/ops/teststate"
)

func TestRexDownListsOnlyWorktreesMadeAfterTeamStartOrHire(t *testing.T) {
	for _, worker := range []bool{false, true} {
		target := "demo"
		if worker {
			target = "demo-helper"
		}
		t.Run(target, func(t *testing.T) {
			f, root := newCLIRex(t)
			mustRun(t, "new", "demo")
			at := time.Unix(100, 0)
			want, excluded := cliWorktrees(t, f, at)
			lead := cliBlock(1, "demo-lead", "idle")
			team := cliWindow(1, "demo", lead)
			windows := []cliRexWindow{team}
			if worker {
				helper := cliBlock(2, "demo-helper", "idle")
				windows = append(windows, cliWindow(2, "worker:demo/helper", helper))
				// The older worktree is still newer than the team's launch.
				at = at.Add(-2 * time.Minute)
			}
			registerCLIRunAt(t, f.proj, "demo", "demo", at, windows...)
			if worker {
				if err := teststate.Hire("demo", teststate.Worker{Name: target, From: "lead", Time: time.Unix(100, 0)}); err != nil {
					t.Fatal(err)
				}
			}
			placeCLIWindows(t, root, windows...)
			t.Setenv("REX_BLOCK", cliBlock(3, "caller", "").ID)
			checkCLIWorktreeList(t, want, excluded, mustRun(t, "down", target, "--dry"))
			before := mustRun(t, "down", target, "--dry", "--json")
			history := filepath.Join(f.state, "hergy", "launches", "log.jsonl")
			writeFile(t, history, `{"team":"other","command":"up","time":"2026-01-01T00:00:00Z"}`+"\n")
			if after := mustRun(t, "down", target, "--dry", "--json"); after != before {
				t.Errorf("launch history changed the worktree list: before %s, after %s", before, after)
			}
			onlyCLIRexReads(t, root)
			checkCLIWorktreeList(t, want, excluded, mustRun(t, "down", target))
		})
	}
}

func cliWorktrees(t *testing.T, f *fixture, at time.Time) (want, excluded string) {
	t.Helper()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", f.proj}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	t.Setenv("GIT_AUTHOR_DATE", "2026-01-01T00:00:00Z")
	t.Setenv("GIT_COMMITTER_DATE", "2026-01-01T00:00:00Z")
	git("-c", "user.email=test@example.com", "-c", "user.name=Fixture", "commit", "-q", "--allow-empty", "-m", "base")
	for _, item := range []struct {
		name string
		at   time.Time
		path *string
	}{
		{"before", at.Add(-time.Minute), &excluded},
		{"after", at.Add(time.Minute), &want},
	} {
		path := filepath.Join(filepath.Dir(f.proj), item.name)
		git("worktree", "add", "-qb", item.name, path)
		record := filepath.Join(f.proj, ".git", "worktrees", item.name, "gitdir")
		if err := os.Chtimes(record, item.at, item.at); err != nil {
			t.Fatal(err)
		}
		*item.path = path
	}
	return want, excluded
}

func checkCLIWorktreeList(t *testing.T, want, excluded, out string) {
	t.Helper()
	if !strings.Contains(out, "worktree: "+want) || strings.Contains(out, excluded) {
		t.Errorf("wrong worktrees around the cutoff:\n%s", out)
	}
}
