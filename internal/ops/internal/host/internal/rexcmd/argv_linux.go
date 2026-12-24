package rexcmd

import (
	"bytes"
	"fmt"
	"os"
)

func processArgv(pid int) ([]string, error) {
	//nolint:gosec // The proc path consists only of the observed numeric PID.
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return nil, err
	}
	return splitArgv(raw, bytes.Count(raw, []byte{0}))
}
