package rexclient

import (
	"bytes"
	"encoding/binary"

	"golang.org/x/sys/unix"
)

func processArgv(pid int) ([]string, error) {
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return nil, err
	}
	return darwinArgv(raw)
}

func darwinArgv(raw []byte) ([]string, error) {
	if len(raw) < 4 {
		return nil, errProcessArgs
	}
	count := int(binary.NativeEndian.Uint32(raw[:4]))
	_, rest, found := bytes.Cut(raw[4:], []byte{0})
	if !found {
		return nil, errProcessArgs
	}
	// kern.procargs2 starts with the executable path and padding, then
	// argc NUL-terminated words and finally the environment.
	return splitArgv(bytes.TrimLeft(rest, "\x00"), count)
}
