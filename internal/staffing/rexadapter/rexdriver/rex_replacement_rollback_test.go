package rexdriver

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestRecoveryReplacementRollbackPreservesCloseOrderAndRegistration(t *testing.T) {
	focusErr := errors.New("new pane could not take focus")
	closeOldErr := errors.New("old pane could not close")
	closeNewErr := errors.New("new pane could not close")
	for _, tc := range []struct {
		name        string
		failFocus   bool
		failUndo    bool
		calls       []string
		wantFailure error
	}{
		{"focus failure restores original", true, false, []string{"session.view", "run", "focus new", "close new"}, focusErr},
		{"focus failure retains both panes", true, true, []string{"session.view", "run", "focus new", "close new"}, focusErr},
		{"close failure restores original", false, false, []string{"session.view", "run", "focus new", "close old", "focus old", "close new"}, closeOldErr},
		{"close failure retains both panes", false, true, []string{"session.view", "run", "focus new", "close old", "focus old", "close new"}, closeOldErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			t.Setenv("TMPDIR", t.TempDir())
			member := stopHookMember(t)
			member.Resume = &staffing.Resume{SessionValue: "saved-session"}
			r, old, _ := rexClaudeFixture(t, member, true)
			var calls []string
			query := r.query
			r.query = func(ctx context.Context, method string, in, out any) error {
				calls = append(calls, method)
				if err := query(ctx, method, in, out); err != nil {
					return err
				}
				view := out.(*rexView)
				view.Active = view.Windows[0].ID
				view.Windows[0].Focus = old.BlockID
				return nil
			}
			run := r.run
			var newBlock string
			r.run = func(ctx context.Context, in []byte, args ...string) ([]byte, error) {
				if args[0] == "run" {
					calls = append(calls, "run")
					out, err := run(ctx, in, args...)
					var placed struct {
						Blocks []string `json:"block_ids"`
					}
					if err != nil || json.Unmarshal(out, &placed) != nil || len(placed.Blocks) != 1 {
						t.Fatalf("fake placement = %s, %v", out, err)
					}
					newBlock = placed.Blocks[0]
					return out, nil
				}
				var input map[string]string
				if len(args) <= 4 || json.Unmarshal(in, &input) != nil {
					t.Fatalf("unexpected Rex call: %v, %s", args, in)
				}
				switch method, block := args[4], input["block_id"]; {
				case method == "session.focus_block" && block == newBlock:
					calls = append(calls, "focus new")
					if tc.failFocus {
						return nil, focusErr
					}
				case method == "session.focus_block" && block == old.BlockID:
					calls = append(calls, "focus old")
				case method == "block.close" && block == old.BlockID:
					calls = append(calls, "close old")
					return nil, closeOldErr
				case method == "block.close" && block == newBlock:
					calls = append(calls, "close new")
					if tc.failUndo {
						return nil, closeNewErr
					}
				default:
					t.Fatalf("unexpected Rex call: %v, %s", args, in)
				}
				return []byte("{}"), nil
			}
			pane, result, err := r.ReplaceApprovedPane(name.PaneID(old.BlockID), "", member, true, approveTestReplacement(nil),
				func(rexid.Block) (staffing.ReplacementObservation, error) {
					return staffing.ReplacementObservation{}, nil
				})
			if pane != "" || !errors.Is(err, tc.wantFailure) || errors.Is(err, closeNewErr) != tc.failUndo {
				t.Fatalf("pane = %q, error = %v", pane, err)
			}
			if !slices.Equal(calls, tc.calls) {
				t.Fatalf("Rex calls = %q, want %q", calls, tc.calls)
			}
			state, _, err := r.store.Read(r.team)
			if err != nil {
				t.Fatal(err)
			}
			active, ok := state.RexAttempt(old.Label)
			if !ok {
				t.Fatal("missing registration after rollback")
			}
			cleanup := state.Staffing().PendingCleanups()
			if tc.failUndo {
				if !result.Valid() || result.Replacement().Stage != staffing.CleanupPending || active.ID == old.ID ||
					active.BlockID != newBlock || len(cleanup) != 1 || string(cleanup[0].Previous.Pane) != old.BlockID {
					t.Fatalf("rollback failure = %+v, registration = %+v, cleanup = %+v", result, active, cleanup)
				}
			} else if result.Valid() || active.ID != old.ID || active.BlockID != old.BlockID || len(cleanup) != 0 {
				t.Fatalf("restored exchange = %+v, registration = %+v, cleanup = %+v", result, active, cleanup)
			}
		})
	}
}
