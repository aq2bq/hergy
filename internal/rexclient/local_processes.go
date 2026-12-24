package rexclient

import (
	"context"
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// LocalProcessParents reads the process relationships for a local Rex block.
func LocalProcessParents(ctx context.Context) ([]byte, error) {
	return exec.CommandContext(ctx, "/bin/ps", "-ax", "-o", "pid=,ppid=").Output()
}

// LocalTTY returns the terminal belonging to the given local process.
func LocalTTY(ctx context.Context, pid int) (string, error) {
	out, err := exec.CommandContext(ctx, "/bin/ps", "-ax", "-o", "pid=,tty=").Output()
	if err != nil {
		return "", err
	}
	key := strconv.Itoa(pid)
	for line := range strings.SplitSeq(string(out), "\n") {
		columns := strings.Fields(line)
		if len(columns) == 2 && columns[0] == key {
			return columns[1], nil
		}
	}
	return "", nil
}

// LocalProcessStarted returns the observed start time for a local process.
func LocalProcessStarted(ctx context.Context, pid int) (time.Time, error) {
	cmd := exec.CommandContext(ctx, "/bin/ps", "-ax", "-o", "pid=,lstart=")
	cmd.Env = append(cmd.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		return time.Time{}, err
	}
	key := strconv.Itoa(pid)
	for line := range strings.SplitSeq(string(out), "\n") {
		got, started, ok := strings.Cut(strings.TrimSpace(line), " ")
		if ok && got == key {
			return time.ParseInLocation("Mon Jan _2 15:04:05 2006", strings.TrimSpace(started), time.Local)
		}
	}
	return time.Time{}, errors.New("process start time is unavailable")
}
