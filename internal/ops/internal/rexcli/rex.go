// Package rexcli runs the Rex CLI without exposing subprocesses to the terminal model.
package rexcli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// Run invokes the local Rex client without starting its server.
func Run(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	bin, err := rexExecutable()
	if err != nil {
		return nil, err
	}
	//nolint:gosec // G204: call the resolved Rex executable directly with protocol arguments.
	cmd := exec.CommandContext(ctx, bin, append([]string{"--autostart=false", "--color=never"}, args...)...)
	cmd.Stdin = bytes.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return out, fmt.Errorf("rex %s: %s: %w", args[0], bytes.TrimSpace(stderr.Bytes()), err)
	}
	return out, nil
}

func rexExecutable() (string, error) {
	if dir := os.Getenv("REX_BIN_DIR"); filepath.IsAbs(dir) {
		if bin, err := exec.LookPath(filepath.Join(dir, "rex")); err == nil {
			return bin, nil
		}
	}
	if bin, err := exec.LookPath("rex"); err == nil {
		return bin, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return exec.LookPath(filepath.Join(home, "Library", "Application Support", "com.superlogical.rex", "RexServer",
		"Versions", "Current", "Rex Server.app", "Contents", "MacOS", "rex"))
}
