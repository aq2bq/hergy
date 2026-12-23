package host

import (
	"errors"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/ops/internal/harness"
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
	processes, err := exec.CommandContext(r.ctx, "ps", "-ax", "-o", "pid=,ppid=").Output()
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
	Presence recovery.Presence
	block    rexid.Block
	screen   string
	atime    int64
	pid      int
	state    recovery.Reason
}

const ShellQuiet = 10 * time.Second

func (p RecoveryPane) QuietSince(previous RecoveryPane, since, now time.Time) bool {
	return p.Presence == recovery.Shell && p == previous && !now.Before(since.Add(ShellQuiet)) &&
		p.atime != 0 && p.atime <= now.Add(-ShellQuiet).UnixNano()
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
	p := RecoveryPane{block: block, pid: proc.Foreground.PID}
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
		if p.pid != 0 {
			p.Presence = recovery.Live
		}
		return p, nil
	}
	p.screen, err = r.capture(block)
	if err != nil {
		return p, err
	}
	p.atime, err = r.ttyAccess(p.pid)
	if err == nil {
		p.Presence = recovery.Shell
	}
	return p, err
}

func (p RecoveryPane) LiveObservation() (recovery.Reason, int, time.Time) {
	var atime time.Time
	if p.atime != 0 {
		atime = time.Unix(0, p.atime)
	}
	return p.state, p.pid, atime
}

// ReadLiveRecoveryPane checks the live Claude and its own tty and transcript.
func (r *Rex) ReadLiveRecoveryPane(pane name.PaneID, start definition.Start, session string) (RecoveryPane, error) {
	block, err := r.blockFor(pane)
	if err != nil {
		return RecoveryPane{}, err
	}
	return r.readLiveRecoveryPane(block, start, session)
}

func (r *Rex) readLiveRecoveryPane(block rexid.Block, start definition.Start, session string) (RecoveryPane, error) {
	p := RecoveryPane{block: block, state: recovery.Unknown}
	process, err := r.process(block)
	if err != nil {
		return p, err
	}
	fg := process.Foreground
	if start.Kind != "claude" || process.LastExit != nil || fg.PID == 0 || fg.Name != "claude" || fg.Cwd != start.Cwd {
		return p, nil
	}
	p.Presence, p.pid = recovery.Live, fg.PID
	reports, err := r.statuses(block)
	if err != nil || len(reports) != 0 {
		return p, err
	}
	vt, err := rexFromControl(r, func(call func(string, any, any) error) (string, error) {
		return formatRexAs(func(method string, args, out any) error {
			return call(terminalMethod+method, map[string]any{"session_id": r.session.String(), "block_id": block.String(), "args": args}, out)
		}, func() bool { return true }, "vt")
	})
	if err != nil {
		return p, err
	}
	driver := harness.Lookup(start.Kind)
	p.state = driver.RecoveryState(vt, true)
	if p.state != recovery.Resting && p.state != recovery.Turn && p.state != recovery.Background {
		return p, nil
	}
	started, err := r.processStarted(p.pid)
	if err != nil {
		return p, err
	}
	hadTurn, err := harness.ClaudeTurnSince(r.ctx, start, session, started)
	if err != nil {
		return p, err
	}
	p.state = driver.RecoveryState(vt, hadTurn)
	p.atime, err = r.ttyAccess(p.pid)
	return p, err
}

func (r *Rex) processStarted(pid int) (time.Time, error) {
	cmd := exec.CommandContext(r.ctx, "ps", "-o", "lstart=", "-p", strconv.Itoa(pid))
	cmd.Env = append(cmd.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		return time.Time{}, err
	}
	return time.ParseInLocation("Mon Jan _2 15:04:05 2006", strings.TrimSpace(string(out)), time.Local)
}

func (r *Rex) ttyAccess(pid int) (int64, error) {
	result, err := exec.CommandContext(r.ctx, "ps", "-o", "tty=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return 0, err
	}
	tty := strings.TrimSpace(string(result))
	if len(tty) > 1 && tty[0] == 's' {
		if _, err := strconv.Atoi(tty[1:]); err == nil {
			tty = "tty" + tty
		}
	}
	if tty == "" || tty == "??" || tty == "?" || path.Clean(tty) != tty || strings.HasPrefix(tty, "/") || strings.HasPrefix(tty, ".") {
		return 0, errRexLayout
	}
	var stat unix.Stat_t
	if err := unix.Stat(path.Join("/dev", tty), &stat); err != nil {
		return 0, err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFCHR {
		return 0, errRexLayout
	}
	return stat.Atim.Nano(), nil
}

// RecoverySession selects the session Rex chose, or the run's last recorded session.
func (r *Rex) RecoverySession(a runningstate.RexAttempt) (string, error) {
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
	return a.SessionID, nil
}

var ErrRecoveryChanged = errors.New("recovery pane changed")

// ReplaceRecoveryPane resumes the selected session and closes the old block.
func (r *Rex) ReplaceRecoveryPane(p RecoveryPane, member *definition.Start, inheritFocus bool) (name.PaneID, error) {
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
			_, _, last := after.LiveObservation()
			if after != p || after.state != recovery.Resting || !recovery.TerminalQuiet(last, time.Now()) {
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
