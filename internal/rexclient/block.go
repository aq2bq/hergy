package rexclient

import (
	"path"
	"time"
)

// TerminalMethod is the Rex terminal creator's RPC namespace.
const TerminalMethod = "com.superlogical.terminal."

// BlockCall invokes a method on a Rex terminal block.
func BlockCall(call func(string, any, any) error, session, block, method string, args, out any) error {
	return call(TerminalMethod+method, map[string]any{"session_id": session, "block_id": block, "args": args}, out)
}

// ProcessIdentity is the native identity of an observed Rex process.
type ProcessIdentity struct {
	PID   int    `json:"PID"`
	Name  string `json:"Name"`
	Argv0 string `json:"Argv0"`
	Path  string `json:"Path"`
	Cwd   string `json:"Cwd"`
}

// MatchesProgram reports whether Rex observed the named program by name or argv0.
func (p ProcessIdentity) MatchesProgram(program string) bool {
	return program != "" && (p.Name == program || (p.Argv0 != "" && path.Base(p.Argv0) == program))
}

// Process is Rex's process observation for a terminal block.
type Process struct {
	Foreground ProcessIdentity   `json:"Foreground"`
	Child      ProcessIdentity   `json:"Child"`
	Ancestors  []ProcessIdentity `json:"Ancestors"`
	LastExit   *struct {
		Code int `json:"exit_code"`
	} `json:"last_exit"`
}

// Exited reports a recorded exit with no live foreground or child process.
func (p Process) Exited() bool {
	return p.LastExit != nil && p.Foreground.PID == 0 && p.Child.PID == 0
}

// ReadProcess reads a terminal block's native process observation.
func ReadProcess(call func(string, any) error) (Process, error) {
	var process Process
	err := call("process", &process)
	return process, err
}

// ProgramStatus is a native program status record reported to Rex.
type ProgramStatus struct {
	State   string
	App     string
	Title   string
	Updated time.Time `json:"updated_at"`
	Owner   ProcessIdentity
}

// ReadProgramStatuses reads all status reports for a terminal block.
func ReadProgramStatuses(call func(string, any) error) ([]ProgramStatus, error) {
	var reports struct{ Records []ProgramStatus }
	err := call("program_status", &reports)
	return reports.Records, err
}
