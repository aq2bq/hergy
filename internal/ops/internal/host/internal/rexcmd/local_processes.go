package rexcmd

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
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
