package rexdriver

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

func TestCleanupRereadsTheOldPaneBeforeClosing(t *testing.T) {
	for _, tc := range []struct {
		name      string
		finalExit int
		close     bool
	}{
		{name: "same exit settles the replacement", close: true},
		{name: "different exit leaves the replacement pending", finalExit: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, observed, old, next := cleanupTeam(t)
			reads := 0
			r.query = func(_ context.Context, method string, in, out any) error {
				switch method {
				case "session.view":
					return cleanupView(old, next, out)
				case rexclient.TerminalMethod + "process":
					if got := in.(map[string]any)["block_id"]; got != old.BlockID {
						t.Fatalf("Rex read pane %q, want old pane %q", got, old.BlockID)
					}
					reads++
					exit := 0
					if reads == 2 {
						exit = tc.finalExit
					}
					return json.Unmarshal(fmt.Appendf(nil, `{"last_exit":{"exit_code":%d}}`, exit), out)
				default:
					t.Fatalf("unexpected Rex request %q", method)
					return nil
				}
			}
			writes := 0
			r.run = func(_ context.Context, body []byte, args ...string) ([]byte, error) {
				writes++
				if len(args) <= 4 || args[4] != "block.close" || string(body) != fmt.Sprintf(`{"block_id":%q}`, old.BlockID) {
					t.Fatalf("unexpected Rex write: %q, %s", args, body)
				}
				return nil, nil
			}
			result := r.AdvancePendingCleanups(t.Context(), observed)
			got, err := r.current()
			if err != nil {
				t.Fatal(err)
			}
			pending := got.Staffing().PendingCleanups()
			active, _ := got.RexAttempt(old.Label)
			if reads != 2 || (len(result) == 1) != tc.close || (writes == 1) != tc.close ||
				(len(pending) == 0) != tc.close || active.ID != next.ID || active.BlockID != next.BlockID {
				t.Fatalf("reads=%d writes=%d result=%+v pending=%+v current=%+v", reads, writes, result, pending, active)
			}
		})
	}
}

func TestPendingOldPaneTerminalEventsWakeTheRexTurnFeed(t *testing.T) {
	key := rexBlockKey{session: feedSession, block: feedBlock}
	next := make(chan struct{})
	f := rexFeed{next: next, cleanupBlocks: map[rexBlockKey]bool{key: true}}
	f.apply(rexclient.Event{Seq: 1, Detail: rexclient.TerminalChanged{Session: key.session, Block: "another-block", Change: rexclient.StatusChanged}})
	select {
	case <-next:
		t.Fatal("an unrelated pane woke the turn feed")
	default:
	}
	f.apply(rexclient.Event{Seq: 2, Detail: rexclient.TerminalChanged{Session: key.session, Block: key.block, Change: rexclient.StatusChanged}})
	select {
	case <-next:
	default:
		t.Fatal("an event for the pending old pane did not wake the turn feed")
	}
}

func cleanupTeam(t *testing.T) (*Rex, staffingfile.Reading, staffingfile.RexAttempt, staffingfile.RexAttempt) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	r := feedTeam(t)
	observed, err := r.current()
	if err != nil {
		t.Fatal(err)
	}
	old, ok := observed.RexAttempt("demo-lead")
	if !ok {
		t.Fatal("fixture has no old pane")
	}
	next, err := r.store.ReplaceRexAttempt(r.team, r.generation, old, "", old.Kind)
	if err != nil {
		t.Fatal(err)
	}
	window, err := rexid.ParseWindow(old.WindowID)
	if err != nil {
		t.Fatal(err)
	}
	block, err := rexid.ParseBlock("block:01a27827-3a33-7c5c-b1d2-efc82d98023d")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.store.PlaceRexAttempt(r.team, r.generation, next, window, block); err != nil {
		t.Fatal(err)
	}
	next.BlockID = block.String()
	if _, err := r.store.ReplacementClosed(r.team, r.generation, next, staffing.CloseRefused); err != nil {
		t.Fatal(err)
	}
	observed, err = r.current()
	if err != nil {
		t.Fatal(err)
	}
	return r, observed, old, next
}

func cleanupView(old, next staffingfile.RexAttempt, out any) error {
	return json.Unmarshal(fmt.Appendf(nil,
		`{"session_id":%q,"windows":[{"window_id":%q,"layers":[{"blocks":[{"block_id":%q,"label":"demo-lead"},{"block_id":%q,"label":"demo-lead"}]}]}]}`,
		feedSession, feedWindow, old.BlockID, next.BlockID), out)
}
