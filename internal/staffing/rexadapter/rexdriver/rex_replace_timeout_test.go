package rexdriver

import (
	"context"
	"errors"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/name"
)

func TestRexReplaceTimeoutKeepsTheRunningMember(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("TMPDIR", t.TempDir())
	member := stopHookMember(t)
	r, old, _ := rexClaudeFixture(t, member, true)
	base := r.run
	r.run = func(ctx context.Context, in []byte, args ...string) ([]byte, error) {
		if args[0] == "run" {
			return nil, context.DeadlineExceeded
		}
		return base(ctx, in, args...)
	}
	if _, err := r.ReplaceBlock(name.PaneID(old.BlockID), "", member, false); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("replacement error = %v, want deadline exceeded", err)
	}
	state, _, err := r.store.Read(r.team)
	if err != nil {
		t.Fatal(err)
	}
	cur, ok := state.RexAttempt(old.Label)
	if !ok || cur.ID != old.ID || cur.BlockID != old.BlockID {
		t.Fatal("the running member's registration was lost")
	}
}
