// Package rexcmd keeps the host Recovery and Turn-taking call sites working
// until those slices move to their own Rex adapters.
package rexcmd

import (
	"context"
	"time"

	"github.com/aq2bq/hergy/internal/ops/internal/rexrules"
	"github.com/aq2bq/hergy/internal/rexclient"
)

// LocalProcessParents reads the native process parent list.
func LocalProcessParents(ctx context.Context) ([]byte, error) {
	return rexclient.LocalProcessParents(ctx)
}

// LocalProcessStarted reads the start time of a local process.
func LocalProcessStarted(ctx context.Context, pid int) (time.Time, error) {
	return rexclient.LocalProcessStarted(ctx, pid)
}

// LocalTTY reads the active terminal for a local process.
func LocalTTY(ctx context.Context, pid int) (string, error) { return rexclient.LocalTTY(ctx, pid) }

// CheckLocalArgs compares the native invocation with its installed rule.
func CheckLocalArgs(pid int, check func([]string) rexrules.Mismatch) (rexrules.Mismatch, error) {
	return rexclient.CheckLocalArgs(pid, check)
}

// Submit runs a Rex script with the given input.
func Submit(ctx context.Context, input []byte, session, block string, timeout int, program string) ([]byte, error) {
	return rexclient.Submit(ctx, input, session, block, timeout, program)
}
