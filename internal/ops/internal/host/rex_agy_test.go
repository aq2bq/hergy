package host

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/ops/internal/harness"
)

func TestRexAgyFailedStartDiscardsTheAttemptAndItsFiles(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
		err  error
	}{
		{name: "refused", err: errors.New("placement refused")},
		{name: "reply lost", err: context.DeadlineExceeded},
		{name: "reply unreadable", raw: "{"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			t.Setenv("TMPDIR", t.TempDir())
			member := stopHookMember(t)
			member.Kind = "agy"
			member.Args = nil
			harness.Wire(member, "demo", harness.Here{})
			r, _, _ := rexClaudeFixture(t, member, false)
			var workspace, envFile string
			r.run = func(_ context.Context, _ []byte, args ...string) ([]byte, error) {
				i := slices.Index(args, "--add-dir")
				if args[0] != "run" || i < 0 || i+1 == len(args) {
					t.Fatalf("unexpected Rex request: %q", args)
				}
				workspace = args[i+1]
				shellArg := slices.Index(args, "hergy-rex")
				if shellArg < 0 || shellArg+1 == len(args) {
					t.Fatalf("missing environment file in %q", args)
				}
				envFile = args[shellArg+1]
				if _, err := os.Stat(envFile); err != nil {
					t.Fatalf("Rex got argv before the environment file existed: %v", err)
				}
				if _, err := os.Stat(filepath.Join(workspace, ".agents", "hooks.json")); err != nil {
					t.Fatalf("Rex got argv before the hook existed: %v", err)
				}
				return []byte(tc.raw), tc.err
			}
			a, err := r.startRex(member, "", "", "", 0)
			if err == nil {
				t.Fatal("start succeeded without a valid placement")
			}
			for _, path := range []string{workspace, envFile} {
				if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("failed start retained %q: %v", filepath.Base(path), err)
				}
			}
			state, _, err := r.store.Read(r.team)
			if err != nil {
				t.Fatal(err)
			}
			cur, kept := state.RexAttempt(a.Label)
			if kept {
				t.Fatalf("unexpected reservation after start: %+v", cur)
			}
		})
	}
}
