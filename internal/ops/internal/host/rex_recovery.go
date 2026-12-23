package host

import (
	"errors"
	"os/exec"
	"path"
	"strconv"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/name"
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
	if err != nil || !before.shellCandidate() {
		return false, err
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
