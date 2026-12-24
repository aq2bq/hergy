package rexclient

import (
	"bytes"
	"fmt"
	"os"
)

func processArgv(pid int) ([]string, error) {
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return nil, err
	}
	return splitArgv(raw, bytes.Count(raw, []byte{0}))
}
