package host

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/ops/internal/recovery"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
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

func TestRexRecoveryShell(t *testing.T) {
	shell := rexProcessIdentity{PID: 100, Name: "zsh", Path: "/bin/zsh"}
	for _, tt := range []struct {
		label string
		proc  rexProcess
		pids  []byte
		want  bool
	}{
		{"plain shell", rexProcess{Child: shell, Foreground: shell}, []byte("100 1\n110 2\n"), true},
		{"background child", rexProcess{Child: shell, Foreground: shell}, []byte("100 1\n110 100\n"), false},
		{"foreground child", rexProcess{Child: shell, Foreground: rexProcessIdentity{PID: 110, Name: "claude"}}, nil, false},
		{"shell absent from process list", rexProcess{Child: shell, Foreground: shell}, []byte("110 2\n"), false},
	} {
		t.Run(tt.label, func(t *testing.T) {
			if got := shellProcess(tt.proc, tt.pids); got != tt.want {
				t.Fatalf("shellProcess = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRecoveryShellMustStayUnchangedBeforeReplacement(t *testing.T) {
	start := time.Unix(1000, 0)
	shell := RecoveryPane{Presence: recovery.Shell, screen: "prompt", LastInput: start, PID: 10}
	if shell.QuietSince(shell, start, start.Add(9*time.Second)) {
		t.Fatal("accepted a shell before the quiet interval")
	}
	if !shell.QuietSince(shell, start, start.Add(10*time.Second)) {
		t.Fatal("unchanged shell was not accepted")
	}
	for _, changed := range []RecoveryPane{
		{Presence: recovery.Shell, screen: "typed draft", LastInput: shell.LastInput, PID: shell.PID},
		{Presence: recovery.Shell, screen: shell.screen, LastInput: shell.LastInput.Add(time.Nanosecond), PID: shell.PID},
		{Presence: recovery.Shell, screen: shell.screen, LastInput: shell.LastInput, PID: shell.PID + 1},
		{Presence: recovery.Live, screen: shell.screen, LastInput: shell.LastInput, PID: shell.PID},
	} {
		if changed.QuietSince(shell, start, start.Add(10*time.Second)) {
			t.Fatalf("accepted a changed observation: %+v", changed)
		}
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
	newPane, err := r.ReplaceRecoveryPane(RecoveryPane{Presence: recovery.Exited, block: block}, member, true)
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
	p := RecoveryPane{Presence: recovery.Live, block: block, State: recovery.Resting, PID: 42,
		LastInput: time.Unix(1000, 0)}
	// The process read at the final check now reports exit. This fixture
	// would record a run or fail on an unexpected Rex command.
	if got, err := r.ReplaceRecoveryPane(p, member, true); got != "" || !errors.Is(err, ErrRecoveryChanged) || len(*commands) != 0 {
		t.Fatalf("changed pane was replaced: %v, %v, commands=%v", got, err, *commands)
	}
	state, _, err := r.store.Read(r.team)
	if attempt, ok := state.RexAttempt(old.Label); err != nil || !ok || attempt.ID != old.ID || attempt.BlockID != old.BlockID {
		t.Fatalf("original attempt was not restored: %+v, %v", attempt, err)
	}
}

func TestLiveRecoveryMatchesPhysicalProjectDirectory(t *testing.T) {
	target, other := t.TempDir(), t.TempDir()
	link := filepath.Join(other, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path string
		want bool
	}{{link, true}, {other, false}} {
		if got, err := sameRecoveryDirectory(target, tc.path); got != tc.want || err != nil {
			t.Fatalf("same project for %q = %v, %v, want %v", tc.path, got, err, tc.want)
		}
	}
}

func TestWatcherPresenceUsesTheForegroundExecutable(t *testing.T) {
	const bin = "/tmp/harness/hergy"
	watcher := rexProcess{Foreground: rexProcessIdentity{PID: 10, Name: "hergy", Path: bin}}
	shell := rexProcess{Foreground: rexProcessIdentity{PID: 11, Name: "zsh", Path: "/bin/zsh"}}
	if !watcher.isWatcher(bin) || shell.isWatcher(bin) || (rexProcess{}).isWatcher(bin) {
		t.Fatal("watcher presence did not follow the live foreground process")
	}
	watcher.Foreground.Path = "/tmp/unrelated/hergy"
	if watcher.isWatcher(bin) {
		t.Fatal("accepted a different executable with the same name")
	}
}

func TestRecoverySessionKeepsSelectionUntilThatInvocationReports(t *testing.T) {
	r := feedTeam(t)
	const selected = "original"
	const reported = "actually-started"
	prior, err := r.current()
	if err != nil {
		t.Fatal(err)
	}
	old, _ := prior.RexAttempt("demo-lead")
	next, err := r.store.ReplaceRexAttempt(r.team, r.generation, old, old.Kind)
	if err != nil {
		t.Fatal(err)
	}
	w, _ := rexid.ParseWindow(feedWindow)
	b, _ := rexid.ParseBlock("block:01a27827-3a33-7c5c-b1d2-efc82d98023d")
	next.SessionID = selected
	if err := r.store.PlaceRexAttempt(r.team, r.generation, next, w, b); err != nil {
		t.Fatal(err)
	}
	next.BlockID = b.String()
	r.query = func(context.Context, string, any, any) error {
		t.Fatal("a known conversation consulted Rex's previous resume records")
		return nil
	}
	if id, err := r.RecoverySession(next); err != nil || id != selected {
		t.Fatalf("before report session = %q, %v", id, err)
	}
	if _, err := r.store.ObserveRexTurn(r.team, r.generation.String(), next.Label, next.ID, next.Kind.String(), b, reported); err != nil {
		t.Fatal(err)
	}
	if id, err := r.RecoverySession(next); err != nil || id != reported {
		t.Fatalf("after report session = %q, %v", id, err)
	}
	state, err := r.current()
	if err != nil {
		t.Fatal(err)
	}
	a, _ := state.Staffing().Agent(next.Label)
	if a.Conversation.Selected.Ref != selected || a.Conversation.Reported != reported {
		t.Fatalf("selection or report lost: %+v", a.Conversation)
	}
}
