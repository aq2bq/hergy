package rexcmd

import (
	"bytes"
	"errors"

	"github.com/aq2bq/hergy/internal/ops/internal/rexrules"
)

// CheckLocalArgs allows the rule check to consume exact argv words without
// putting them in a process observation or returning them to the caller.
func CheckLocalArgs(pid int, check func([]string) rexrules.Mismatch) (rexrules.Mismatch, error) {
	if pid <= 0 {
		return rexrules.Mismatch{}, errProcessArgs
	}
	raw, err := processArgv(pid)
	if err != nil {
		return rexrules.Mismatch{}, errProcessArgs
	}
	return check(raw), nil
}

var errProcessArgs = errors.New("process argument boundaries are unavailable")

func splitArgv(data []byte, count int) ([]string, error) {
	if count <= 0 || count > len(data) {
		return nil, errProcessArgs
	}
	args := make([]string, 0, count)
	for range count {
		word, rest, found := bytes.Cut(data, []byte{0})
		if !found {
			return nil, errProcessArgs
		}
		args = append(args, string(word))
		data = rest
	}
	return args, nil
}
