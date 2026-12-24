package host

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/rexclient/rexid"

	"github.com/aq2bq/hergy/internal/recovery"
	recoveryrex "github.com/aq2bq/hergy/internal/recovery/rexadapter"
	"github.com/aq2bq/hergy/internal/rexclient"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
)

func TestRexRecoveryReadsServerInstance(t *testing.T) {
	r := &Rex{ctx: t.Context(), query: func(_ context.Context, method string, _, out any) error {
		if method != "server.status" {
			t.Fatalf("unexpected request %q", method)
		}
		out.(*rexServerStatus).Instance = "instance-of-this-server"
		return nil
	}}
	got, err := r.Instance()
	if err != nil || got != "instance-of-this-server" {
		t.Fatalf("instance = %q, %v", got, err)
	}
}

func TestRecoveryMoveFollowsOnlyTheActiveFocus(t *testing.T) {
	view := rexView{Active: "active", Windows: []rexWindow{
		{ID: "active", Focus: "other-member"},
		{ID: "inactive", Focus: "recovering"},
	}}
	if view.focuses("recovering") || !view.focuses("other-member") {
		t.Fatal("focus picked a pane in an inactive window")
	}
}

func TestRecoveryReplacementResumesAndMovesFocusBeforeClosingOldBlock(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("TMPDIR", t.TempDir())
	member := stopHookMember(t)
	const session = "8e6ce030-e02e-404c-bc53-dcea3def54e7"
	member.Resume = &staffing.Resume{Args: []string{"--resume", session}, SessionKind: "id", SessionValue: session}
	r, old, commands := rexClaudeFixture(t, member, true)
	query := r.query
	r.query = func(ctx context.Context, method string, in, out any) error {
		if err := query(ctx, method, in, out); err != nil {
			return err
		}
		if view, ok := out.(*rexView); ok {
			view.Active = view.Windows[0].ID
			view.Windows[0].Focus = old.BlockID
		}
		return nil
	}
	run := r.run
	var changes []string
	r.run = func(ctx context.Context, in []byte, args ...string) ([]byte, error) {
		if args[0] == "run" {
			changes = append(changes, "run")
		}
		if args[0] == "api" && len(args) > 5 {
			if args[4] == "session.focus_block" {
				var focus map[string]string
				if err := json.Unmarshal(in, &focus); err != nil || focus["block_id"] == old.BlockID {
					t.Fatalf("unexpected focus request: %s", in)
				}
				changes = append(changes, "focus")
				return []byte("{}"), nil
			}
			if args[4] == "block.close" {
				changes = append(changes, "close")
			}
		}
		return run(ctx, in, args...)
	}
	block, _ := rexid.ParseBlock(old.BlockID)
	observed := recovery.PaneObservation{Presence: recovery.Exited, Pane: staffing.PaneRef(block.String())}
	newPane, result, err := recoveryrex.NewPaneReader(r).ReplaceRecoveryPane(observed, member, true, approveTestReplacement(t, r, observed, member.Resume.SessionValue))
	if err == nil && !result.Valid() {
		t.Fatal("missing Staffing replacement result")
	}
	if err != nil || newPane.String() == old.BlockID {
		t.Fatalf("replacement = %v, %v", newPane, err)
	}
	if !slices.Equal(changes, []string{"run", "focus", "close"}) {
		t.Fatalf("changes = %v", changes)
	}
	if len(*commands) != 1 || !slices.Contains((*commands)[0], session) {
		t.Fatalf("commands = %v", *commands)
	}
	state, _, err := r.store.Read(r.team)
	if attempt, _ := state.RexAttempt(old.Label); err != nil || attempt.ID == old.ID ||
		attempt.BlockID != newPane.String() || attempt.SessionID != session {
		t.Fatalf("attempt = %+v, %v", attempt, err)
	}
}

func TestLiveRecoveryFinalCheckKeepsTheOriginalBlock(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	member := stopHookMember(t)
	const session = "8e6ce030-e02e-404c-bc53-dcea3def54e7"
	member.Resume = &staffing.Resume{Args: []string{"--resume", session}, SessionKind: "id", SessionValue: session}
	r, old, commands := rexClaudeFixture(t, member, true)
	block, _ := rexid.ParseBlock(old.BlockID)
	p := recovery.PaneObservation{Presence: recovery.Live, Pane: staffing.PaneRef(block.String()), State: recovery.Resting, PID: 42,
		LastInput: time.Unix(1000, 0)}
	// The process read at the final check now reports exit. This fixture
	// would record a run or fail on an unexpected Rex command.
	if got, _, err := recoveryrex.NewPaneReader(r).ReplaceRecoveryPane(p, member, true, approveTestReplacement(t, r, p, member.Resume.SessionValue)); got != "" || !errors.Is(err, recovery.ErrPaneChanged) || len(*commands) != 0 {
		t.Fatalf("changed pane was replaced: %v, %v, commands=%v", got, err, *commands)
	}
	state, _, err := r.store.Read(r.team)
	if attempt, ok := state.RexAttempt(old.Label); err != nil || !ok || attempt.ID != old.ID || attempt.BlockID != old.BlockID {
		t.Fatalf("original attempt was not restored: %+v, %v", attempt, err)
	}
}

func TestWatcherPresenceUsesTheForegroundExecutable(t *testing.T) {
	const bin = "/tmp/harness/hergy"
	watcher := rexclient.Process{Foreground: rexclient.ProcessIdentity{PID: 10, Name: "hergy", Path: bin}}
	shell := rexclient.Process{Foreground: rexclient.ProcessIdentity{PID: 11, Name: "zsh", Path: "/bin/zsh"}}
	if !staffingrex.WatcherProcess(watcher, bin) || staffingrex.WatcherProcess(shell, bin) || staffingrex.WatcherProcess(rexclient.Process{}, bin) {
		t.Fatal("watcher presence did not follow the live foreground process")
	}
	watcher.Foreground.Path = "/tmp/unrelated/hergy"
	if staffingrex.WatcherProcess(watcher, bin) {
		t.Fatal("accepted a different executable with the same name")
	}
}

func approveTestReplacement(t *testing.T, r *Rex, pane recovery.PaneObservation, session string) func(staffing.Agent, staffing.ReplacementRequest) recovery.ReplacementApproval {
	t.Helper()
	run, err := r.current()
	if err != nil {
		t.Fatal(err)
	}
	launch := run.Staffing()
	agent, ok := launch.Agent("demo-lead")
	if !ok {
		t.Fatal("missing agent")
	}
	now := time.Now()
	o := recovery.Observation{Agent: agent.Ref, Presence: pane.Presence, On: pane.State, PID: pane.PID, Started: pane.Started, LastInput: pane.LastInput}
	var record recovery.Record
	record.Step(launch.Ref(), "old", now.Add(-time.Minute), []recovery.Observation{o})
	record.Step(launch.Ref(), "new", now.Add(-time.Minute), []recovery.Observation{o})
	claim := record.Step(launch.Ref(), "new", now, []recovery.Observation{o})
	if !record.MayClaim(claim, pane, now) || !record.Begin(*claim, now) {
		t.Fatal("could not claim the test replacement")
	}
	check := staffing.CheckConversation(staffing.ConversationRef(session), staffing.ConversationStored)
	record.RecordRestart(claim.Member(), check.Ref())
	return func(current staffing.Agent, request staffing.ReplacementRequest) recovery.ReplacementApproval {
		return record.ApproveReplacement(*claim, current, request, pane, check, agent.Conversation.Active())
	}
}
