package host

import (
	"errors"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/ops/internal/harness"
	"github.com/aq2bq/hergy/internal/ops/internal/host/internal/rexcmd"
	"github.com/aq2bq/hergy/internal/ops/internal/recovery"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
	"golang.org/x/sys/unix"
)

type rexServerStatus struct {
	Instance string `json:"instance_id"`
}

func rexInstance(call func(string, any, any) error) (string, error) {
	var status rexServerStatus
	if err := call("server.status", struct{}{}, &status); err != nil {
		return "", err
	}
	if status.Instance == "" {
		return "", errors.New("Rex server.status did not report an instance_id")
	}
	return status.Instance, nil
}

// Instance identifies the running Rex server.
func (r *Rex) Instance() (string, error) {
	return rexFromControl(r, rexInstance)
}

func (p rexProcess) shellCandidate() bool {
	if p.LastExit != nil || p.Foreground.PID <= 0 || p.Foreground.PID != p.Child.PID {
		return false
	}
	bin := path.Base(p.Child.Path)
	if !path.IsAbs(p.Child.Path) || bin != p.Foreground.Name {
		return false
	}
	switch bin {
	case "zsh", "bash", "sh", "fish", "dash", "ksh", "ash", "nu", "yash":
		return true
	default:
		return false
	}
}

func shellProcess(p rexProcess, processes []byte) bool {
	if !p.shellCandidate() {
		return false
	}
	pid := strconv.Itoa(p.Child.PID)
	found := false
	for line := range strings.SplitSeq(string(processes), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		if fields[1] == pid {
			return false
		}
		found = found || fields[0] == pid
	}
	return found
}

// RecoveryShell verifies that the pane holds a shell without any child process.
func (r *Rex) RecoveryShell(pane name.PaneID) (bool, error) {
	block, err := r.blockFor(pane)
	if err != nil {
		return false, err
	}
	before, err := r.process(block)
	if err != nil {
		return false, err
	}
	return r.recoveryShell(block, before)
}

func (r *Rex) recoveryShell(block rexid.Block, before rexProcess) (bool, error) {
	if !before.shellCandidate() {
		return false, nil
	}
	processes, err := rexcmd.LocalProcessParents(r.ctx)
	if err != nil {
		return false, err
	}
	if !shellProcess(before, processes) {
		return false, nil
	}
	after, err := r.process(block)
	return err == nil && after.shellCandidate() && after.Child == before.Child, err
}

// RecoveryPane records the facts that must still hold when the pane is replaced.
type RecoveryPane struct {
	Presence  recovery.Presence
	State     recovery.Reason
	PID       int
	LastInput time.Time
	block     rexid.Block
	screen    string
	started   time.Time
}

const shellQuiet = 10 * time.Second

// QuietSince requires the same shell, screen and tty access through the quiet interval.
func (p RecoveryPane) QuietSince(previous RecoveryPane, since, now time.Time) bool {
	return p.Presence == recovery.Shell && p == previous && !now.Before(since.Add(shellQuiet)) &&
		!p.LastInput.IsZero() && !p.LastInput.After(now.Add(-shellQuiet))
}

// ReadRecoveryPane reads a registered block while its member is in recovery.
func (r *Rex) ReadRecoveryPane(pane name.PaneID) (RecoveryPane, error) {
	block, err := r.blockFor(pane)
	if err != nil {
		return RecoveryPane{}, err
	}
	return r.readRecoveryPane(block)
}

func (r *Rex) readRecoveryPane(block rexid.Block) (RecoveryPane, error) {
	proc, err := r.process(block)
	p := RecoveryPane{block: block, PID: proc.Foreground.PID}
	if err != nil {
		return p, err
	}
	if proc.exited() {
		p.Presence = recovery.Exited
		return p, nil
	}
	shell, err := r.recoveryShell(block, proc)
	if err != nil {
		return p, err
	}
	if !shell {
		if p.PID != 0 {
			p.Presence = recovery.Live
		}
		return p, nil
	}
	p.screen, err = r.capture(block)
	if err != nil {
		return p, err
	}
	p.LastInput, err = r.ttyAccess(p.PID)
	if err == nil {
		p.Presence = recovery.Shell
	}
	return p, err
}

// ReadLiveRecoveryPane checks the live agent and its own tty and transcript.
func (r *Rex) ReadLiveRecoveryPane(pane name.PaneID, start staffing.MemberStart, session string) (RecoveryPane, error) {
	block, err := r.blockFor(pane)
	if err != nil {
		return RecoveryPane{}, err
	}
	return r.readLiveRecoveryPane(block, start, session)
}

func (r *Rex) readLiveRecoveryPane(block rexid.Block, start staffing.MemberStart, session string) (RecoveryPane, error) {
	p := RecoveryPane{block: block, State: recovery.Unknown}
	process, err := r.process(block)
	if err != nil {
		return p, err
	}
	fg := process.Foreground
	driver := harness.Lookup(start.Kind).LiveRecovery()
	if process.LastExit != nil || fg.PID <= 0 || !driver.MatchesProcess(fg.Name) {
		return p, nil
	}
	p.Presence, p.PID = recovery.Live, fg.PID
	if same, err := sameRecoveryDirectory(fg.Cwd, start.Cwd); err != nil || !same {
		return p, err
	}
	reports, err := r.statuses(block)
	if err != nil || len(reports) != 0 {
		return p, err
	}
	vt, err := r.captureLiveRecovery(block)
	if err != nil {
		return p, err
	}
	p.State = driver.ScreenState(vt, true)
	switch p.State {
	case recovery.Resting, recovery.Turn, recovery.Background:
	case recovery.Unknown:
		if driver.ScreenState(vt, false) != recovery.Resting {
			return p, nil
		}
	default:
		return p, nil
	}
	p.started, err = rexcmd.LocalProcessStarted(r.ctx, p.PID)
	if err != nil {
		return p, err
	}
	hadTurn, err := r.liveHadTurn(p, start, session, driver)
	if err != nil {
		return p, err
	}
	if !hadTurn {
		p.State = driver.ScreenState(vt, false)
	}
	if p.State == recovery.Resting {
		p.LastInput, err = r.ttyAccess(p.PID)
	}
	return p, err
}

func (r *Rex) captureLiveRecovery(block rexid.Block) (string, error) {
	return rexFromControl(r, func(call func(string, any, any) error) (string, error) {
		return formatRexAs(func(method string, args, out any) error {
			return call(terminalMethod+method, map[string]any{"session_id": r.session.String(), "block_id": block.String(), "args": args}, out)
		}, func() bool { return true }, "vt")
	})
}

// Keep programs launched in another project out of this team's recovery.
func sameRecoveryDirectory(observed, configured string) (bool, error) {
	if observed == configured {
		return true, nil
	}
	actual, err := os.Stat(observed)
	if err != nil {
		return false, err
	}
	expected, err := os.Stat(configured)
	return err == nil && os.SameFile(actual, expected), err
}

type liveTurnHistory struct {
	block   rexid.Block
	pid     int
	started time.Time
	session string
	kind    agentkind.Kind
	turns   harness.TurnHistory
}

func (r *Rex) liveHadTurn(p RecoveryPane, start staffing.MemberStart, session string, driver harness.LiveRecovery) (bool, error) {
	key := start.Name.String()
	entry := r.liveTurns[key]
	if entry.block != p.block || entry.pid != p.PID || entry.started != p.started ||
		entry.session != session || entry.kind != start.Kind {
		entry = liveTurnHistory{block: p.block, pid: p.PID, started: p.started, session: session, kind: start.Kind,
			turns: driver.History(start, session, p.started)}
		if r.liveTurns == nil {
			r.liveTurns = make(map[string]liveTurnHistory)
		}
		r.liveTurns[key] = entry
	}
	return entry.turns.HadTurn(r.ctx)
}

func (r *Rex) ttyAccess(pid int) (time.Time, error) {
	tty, err := rexcmd.LocalTTY(r.ctx, pid)
	if err != nil {
		return time.Time{}, err
	}
	if len(tty) > 1 && tty[0] == 's' {
		if _, err := strconv.Atoi(tty[1:]); err == nil {
			tty = "tty" + tty
		}
	}
	if tty == "" || tty == "??" || tty == "?" || path.Clean(tty) != tty || strings.HasPrefix(tty, "/") || strings.HasPrefix(tty, ".") {
		return time.Time{}, errRexLayout
	}
	var stat unix.Stat_t
	if err := unix.Stat(path.Join("/dev", tty), &stat); err != nil {
		return time.Time{}, err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFCHR {
		return time.Time{}, errRexLayout
	}
	return time.Unix(0, stat.Atim.Nano()), nil
}

// RecoverySession uses the invocation's report or its selected conversation.
// Older registrations can supply a Rex resume observation when both are absent.
func (r *Rex) RecoverySession(a runningstate.RexAttempt) (string, error) {
	state, err := r.current()
	if err != nil {
		return "", err
	}
	agent, exists := state.Staffing().Agent(a.Label)
	if !exists || agent.Ref.ID != staffing.InvocationID(a.ID) || agent.Ref.Pane != staffing.PaneRef(a.BlockID) {
		return "", staffing.ErrRunChanged
	}
	if id := agent.Conversation.Active(); id != "" {
		return string(id), nil
	}
	block, err := rexid.ParseBlock(a.BlockID)
	if err != nil {
		return "", err
	}
	result, err := rexBlockRead[struct {
		Records []struct {
			Chosen  bool
			Command []string
		}
	}](r, block, "program_resume_records")
	if err != nil {
		return "", err
	}
	for _, record := range result.Records {
		if record.Chosen {
			if id := harness.Lookup(a.Kind).ReportedSession(record.Command); id != "" {
				return id, nil
			}
		}
	}
	return "", nil
}

// ErrRecoveryChanged reports that the last check did not match the observed pane.
var ErrRecoveryChanged = errors.New("recovery pane changed")

// ReplaceRecoveryPane resumes the selected session and closes the old block.
func (r *Rex) ReplaceRecoveryPane(p RecoveryPane, member *staffing.MemberStart, inheritFocus bool) (name.PaneID, error) {
	view, run, err := r.observation()
	if err != nil {
		return "", err
	}
	old, err := rexPlacement(view, run, name.PaneID(p.block.String()))
	if err != nil {
		return "", err
	}
	if member.Resume == nil || member.Resume.SessionValue == "" || old.Label != member.Name.String() {
		return "", errRexLayout
	}
	return r.replaceBlock(old, member, inheritFocus && view.focuses(old.BlockID), func() error {
		if p.Presence == recovery.Live {
			after, err := r.readLiveRecoveryPane(p.block, *member, member.Resume.SessionValue)
			if err != nil {
				return err
			}
			if after != p || after.State != recovery.Resting || !recovery.TerminalQuiet(after.LastInput, time.Now()) {
				return ErrRecoveryChanged
			}
			return nil
		}
		now, err := r.readRecoveryPane(p.block)
		if err != nil {
			return err
		}
		if now != p || (p.Presence != recovery.Shell && p.Presence != recovery.Exited) {
			return ErrRecoveryChanged
		}
		return nil
	})
}
