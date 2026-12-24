package rexclient

import (
	"bytes"
	"errors"
)

// CheckLocalArgs supplies exact argv words to a check without
// putting them in a process observation or returning them to the caller.
func CheckLocalArgs[T any](pid int, check func([]string) T) (T, error) {
	var zero T
	if pid <= 0 {
		return zero, errProcessArgs
	}
	raw, err := processArgv(pid)
	if err != nil {
		return zero, errProcessArgs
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
