package harness

import (
	"context"

	"github.com/aq2bq/hergy/internal/ops/internal/recovery"
)

// Driver owns how one kind starts and reports its state in Rex.
type Driver struct {
	doneReply      DoneReply
	plan           func(Invocation) (Program, error)
	forget         func(string, string) error
	entry          launchEntry
	hook           Hook
	transcript     Transcript
	resume         Resume
	kind           string
	app            string
	recoveryScreen func(string, bool) recovery.Reason
	ready          func(string, func() (string, error)) (string, error)
}

var drivers = map[string]Driver{
	"claude":   claudeDriver,
	"codex":    codexDriver,
	"opencode": openCode,
	"agy":      agy,
}

// Lookup returns the driver for kind, including the defaults for other kinds.
func Lookup(kind string) Driver {
	driver := drivers[kind]
	driver.kind = kind
	return driver
}

// App is the name the harness reports to Rex.
func (d Driver) App() string {
	if d.app != "" {
		return d.app
	}
	return d.kind
}

// Ready interprets the matching Rex state, reading the screen only if needed.
func (d Driver) Ready(state string, capture func() (string, error)) (string, error) {
	if d.ready != nil {
		return d.ready(state, capture)
	}
	return state, nil
}

// DoneReply reads the final reply when a driver's done report can end a turn.
type DoneReply func(context.Context, string) (string, error)

// DoneReply reports whether Rex's done status can stand in for a missing hook.
func (d Driver) DoneReply() (DoneReply, bool) { return d.doneReply, d.doneReply != nil }

// RecoveryState interprets the harness input area and activity from a VT capture.
// hadTurn reports whether the transcript has messages from this process.
func (d Driver) RecoveryState(screen string, hadTurn bool) recovery.Reason {
	if d.recoveryScreen == nil {
		return recovery.Unknown
	}
	return d.recoveryScreen(screen, hadTurn)
}
