package rexadapter

import (
	"context"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"golang.org/x/sys/unix"
)

// Presence interprets the process already read by the shared feed. A shell
// candidate still requires a child-process check before replacement.
func Presence(process rexclient.Process) recovery.Presence {
	switch {
	case process.Exited():
		return recovery.Exited
	case shellCandidate(process):
		return recovery.Shell
	case process.Foreground.PID != 0:
		return recovery.Live
	default:
		return recovery.Unavailable
	}
}

func shellCandidate(p rexclient.Process) bool {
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

// shellHasNoChild verifies the shell against a local process listing.
func shellHasNoChild(p rexclient.Process, processes []byte) bool {
	if !shellCandidate(p) {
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

func isChildlessShell(ctx context.Context, read func(string, any) error, before rexclient.Process) (bool, error) {
	processes, err := rexclient.LocalProcessParents(ctx)
	if err != nil {
		return false, err
	}
	if !shellHasNoChild(before, processes) {
		return false, nil
	}
	after, err := rexclient.ReadProcess(read)
	return err == nil && shellCandidate(after) && after.Child == before.Child, err
}

// ReadPane observes a shell, exited process, or live process.
func ReadPane(ctx context.Context, pane staffing.PaneRef, read func(string, any) error, capture func() (string, error)) (recovery.PaneObservation, error) {
	proc, err := rexclient.ReadProcess(read)
	p := recovery.PaneObservation{Pane: pane, PID: proc.Foreground.PID}
	if err != nil {
		return p, err
	}
	switch presence := Presence(proc); presence {
	case recovery.Exited, recovery.Live, recovery.Unavailable:
		p.Presence = presence
		return p, nil
	case recovery.Shell:
		shell, err := isChildlessShell(ctx, read, proc)
		if err != nil {
			return p, err
		}
		if !shell {
			p.Presence = recovery.Live
			return p, nil
		}
	}
	p.Screen, err = capture()
	if err != nil {
		return p, err
	}
	p.LastInput, err = ttyAccess(ctx, p.PID)
	if err == nil {
		p.Presence = recovery.Shell
	}
	return p, err
}

// ReadLivePane observes the silent live agent, its screen and its transcript.
func (r *LiveReader) ReadLivePane(ctx context.Context, pane staffing.PaneRef, start staffing.MemberStart, session string,
	read func(string, any) error, capture func() (string, error)) (recovery.PaneObservation, error) {
	p := recovery.PaneObservation{Pane: pane, State: recovery.Unknown}
	process, err := rexclient.ReadProcess(read)
	if err != nil {
		return p, err
	}
	fg := process.Foreground
	driver := agentcli.Lookup(start.Kind).LiveRecovery()
	if process.LastExit != nil || fg.PID <= 0 || !driver.MatchesProcess(fg.Name) {
		return p, nil
	}
	p.Presence, p.PID = recovery.Live, fg.PID
	if same, err := sameDirectory(fg.Cwd, start.Cwd); err != nil || !same {
		return p, err
	}
	reports, err := rexclient.ReadProgramStatuses(read)
	if err != nil || len(reports) != 0 {
		return p, err
	}
	vt, err := capture()
	if err != nil {
		return p, err
	}
	screen := driver.ObserveScreen(vt)
	p.State = screenReason(screen, true)
	switch p.State {
	case recovery.Resting, recovery.Turn, recovery.Background:
	case recovery.Unknown:
		if screenReason(screen, false) != recovery.Resting {
			return p, nil
		}
	default:
		return p, nil
	}
	p.Started, err = rexclient.LocalProcessStarted(ctx, p.PID)
	if err != nil {
		return p, err
	}
	hadTurn, err := r.hadTurn(ctx, p, start, session, driver)
	if err != nil {
		return p, err
	}
	if !hadTurn {
		p.State = screenReason(screen, false)
	}
	if p.State == recovery.Resting {
		p.LastInput, err = ttyAccess(ctx, p.PID)
	}
	return p, err
}

// screenReason combines the capture with whether this process has had a turn.
// The footer describes activity only after that point. A truncated footer
// cannot establish that an agent with empty input is resting.
func screenReason(screen agentcli.ScreenObservation, hadTurn bool) recovery.Reason {
	switch {
	case screen.Question:
		return recovery.Question
	case hadTurn && screen.BackgroundHint:
		return recovery.Background
	case hadTurn && screen.InterruptHint:
		return recovery.Turn
	case screen.Input == agentcli.ScreenInputDraft:
		return recovery.Draft
	case screen.Input == agentcli.ScreenInputEmpty && (!hadTurn || screen.CompleteFooter):
		return recovery.Resting
	default:
		return recovery.Unknown
	}
}

// sameDirectory keeps programs launched in another project out of recovery.
func sameDirectory(observed, configured string) (bool, error) {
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

// LiveReader retains transcript readers while their pane, process and
// conversation still match the observation.
type LiveReader struct {
	history map[string]liveHistory
}

type liveHistory struct {
	pane    staffing.PaneRef
	pid     int
	started time.Time
	session string
	kind    agentkind.Kind
	turns   agentcli.TurnHistory
}

func (r *LiveReader) hadTurn(ctx context.Context, p recovery.PaneObservation, start staffing.MemberStart, session string, driver agentcli.LiveRecovery) (bool, error) {
	key := start.Name.String()
	h := r.history[key]
	if h.pane != p.Pane || h.pid != p.PID || !h.started.Equal(p.Started) || h.session != session || h.kind != start.Kind {
		h = liveHistory{pane: p.Pane, pid: p.PID, started: p.Started, session: session, kind: start.Kind,
			turns: driver.History(staffingrex.SessionEnvironment(start), session, p.Started)}
		if r.history == nil {
			r.history = make(map[string]liveHistory)
		}
		r.history[key] = h
	}
	return h.turns.HadTurn(ctx)
}

func ttyAccess(ctx context.Context, pid int) (time.Time, error) {
	tty, err := rexclient.LocalTTY(ctx, pid)
	if err != nil {
		return time.Time{}, err
	}
	if len(tty) > 1 && tty[0] == 's' {
		if _, err := strconv.Atoi(tty[1:]); err == nil {
			tty = "tty" + tty
		}
	}
	if tty == "" || tty == "??" || tty == "?" || path.Clean(tty) != tty || strings.HasPrefix(tty, "/") || strings.HasPrefix(tty, ".") {
		return time.Time{}, rexclient.ErrScreenChanged
	}
	var stat unix.Stat_t
	if err := unix.Stat(path.Join("/dev", tty), &stat); err != nil {
		return time.Time{}, err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFCHR {
		return time.Time{}, rexclient.ErrScreenChanged
	}
	return time.Unix(0, stat.Atim.Nano()), nil
}
