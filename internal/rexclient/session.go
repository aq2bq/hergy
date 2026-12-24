package rexclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/rexclient/rexid"
)

// SessionRequest is a command to run in the first block of a new session.
type SessionRequest struct {
	Label, Server, Dir string
	Command, Env       []string
	Output             func(string, bool)
}

// SessionResult carries the terminal output and the command's own status.
type SessionResult struct {
	ExitCode int
	Warning  error
}

// ErrSessionTaken reports a matching label on the selected Rex server.
var ErrSessionTaken = errors.New("rex session label taken")

// StartRemote creates a session on the selected server and waits for the
// command in its initial block. A failed start closes the session it created.
func StartRemote(ctx context.Context, req SessionRequest, preflight func() error) (SessionResult, error) {
	return startRexSession(ctx, run, req, preflight)
}

type rexCommand func(context.Context, []byte, ...string) ([]byte, error)

var errSession = errors.New("rex session is not bound")

func startRexSession(ctx context.Context, run rexCommand, req SessionRequest, preflight func() error) (SessionResult, error) {
	if req.Label == "" || strings.HasPrefix(req.Label, "-") {
		return SessionResult{}, errSession
	}
	var server []string
	if req.Server != "" {
		server = []string{"-S", req.Server}
	}
	call := func(ctx context.Context, args ...string) ([]byte, error) {
		return run(ctx, nil, slices.Concat(server, args)...)
	}
	list, err := rexSessions(ctx, call)
	if err != nil {
		return SessionResult{}, err
	}
	for _, session := range list {
		if session.Label == req.Label {
			return SessionResult{}, ErrSessionTaken
		}
	}
	if preflight != nil {
		if err := preflight(); err != nil {
			return SessionResult{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return SessionResult{}, err
	}

	// Once creation starts, obtain its IDs even if the caller interrupts, so
	// only the session created by this request can be closed.
	settle := context.WithoutCancel(ctx)
	id, block, err := createRexSession(settle, call, req)
	if err != nil {
		if id.String() != "" {
			_, closeErr := call(settle, "kill", id.String())
			err = errors.Join(err, closeErr)
		}
		return SessionResult{}, err
	}
	return waitRexSession(ctx, call, id, block, req.Output)
}

type rexCall func(context.Context, ...string) ([]byte, error)

// SessionInfo identifies one session reported by Rex.
type SessionInfo struct {
	ID    string `json:"session_id"`
	Label string
}

func rexSessions(ctx context.Context, call rexCall) ([]SessionInfo, error) {
	raw, err := call(ctx, "ls", "--json")
	if err != nil {
		return nil, err
	}
	var list struct {
		Sessions []SessionInfo
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	if list.Sessions == nil {
		return nil, errSession
	}
	return list.Sessions, nil
}

func createRexSession(ctx context.Context, call rexCall, req SessionRequest) (rexid.Session, rexid.Block, error) {
	args := []string{"new", req.Label, "--keep-open", "--json"}
	if req.Server != "" {
		args = append(args, "--interactive")
	}
	if req.Dir != "" {
		args = append(args, "--cwd", req.Dir)
	}
	for _, value := range req.Env {
		args = append(args, "--env", value)
	}
	raw, err := call(ctx, slices.Concat(args, []string{"--"}, req.Command)...)
	if err != nil {
		return rexid.Session{}, rexid.Block{}, err
	}
	var layout struct {
		Session string `json:"session_id"`
		Windows []struct {
			Blocks []string `json:"block_ids"`
		} `json:"initial_windows"`
	}
	if err := json.Unmarshal(raw, &layout); err != nil {
		return rexid.Session{}, rexid.Block{}, err
	}
	id, err := rexid.ParseSession(layout.Session)
	if err != nil {
		return id, rexid.Block{}, err
	}
	if len(layout.Windows) != 1 || len(layout.Windows[0].Blocks) != 1 {
		return id, rexid.Block{}, errSession
	}
	block, err := rexid.ParseBlock(layout.Windows[0].Blocks[0])
	return id, block, err
}

func waitRexSession(ctx context.Context, call rexCall, id rexid.Session, block rexid.Block, output func(string, bool)) (SessionResult, error) {
	raw, waitErr := call(ctx, "wait", "--json", "-s", id.String(), block.String())
	var exit struct {
		Code *int `json:"exit_code"`
	}
	// Rex returns the command's nonzero exit status as its own. The JSON
	// payload distinguishes that exit from Rex's usage and connection errors.
	code := 0
	if err := json.Unmarshal(raw, &exit); err != nil || exit.Code == nil {
		if waitErr == nil {
			waitErr = errors.Join(errSession, err)
		}
	} else {
		code, waitErr = *exit.Code, ctx.Err()
	}
	settle := context.WithoutCancel(ctx)
	screen, captureErr := call(settle, "capture", "-s", id.String(), "-b", block.String(), "--trim", "--unwrap")
	failed := waitErr != nil || code != 0
	if output != nil {
		if failed {
			output(rexSessionTail(screen), true)
		} else {
			output(string(screen), false)
		}
	}
	if failed {
		_, closeErr := call(settle, "kill", id.String())
		return SessionResult{ExitCode: code}, errors.Join(waitErr, captureErr, closeErr)
	}
	_, closeErr := call(settle, "block", "close", "-s", id.String(), block.String())
	return SessionResult{Warning: errors.Join(captureErr, closeErr)}, nil
}

func rexSessionTail(output []byte) string {
	const lines = 30
	start := len(bytes.TrimRight(output, "\n"))
	for range lines {
		start = bytes.LastIndexByte(output[:start], '\n')
		if start < 0 {
			return string(output)
		}
	}
	return string(output[start+1:])
}

// NewCommandSession creates a local session with a command in its first block.
func NewCommandSession(ctx context.Context, req SessionRequest) ([]byte, error) {
	args := []string{"new", req.Label, "--keep-open", "--json"}
	if req.Dir != "" {
		args = append(args, "--cwd", req.Dir)
	}
	for _, env := range req.Env {
		args = append(args, "--env", env)
	}
	return run(ctx, nil, slices.Concat(args, []string{"--"}, req.Command)...)
}

// SessionList is the session.attach_all or session.list reply.
type SessionList struct {
	Raw json.RawMessage `json:"sessions"`
}

// Sessions decodes the attached sessions and validates their server identifiers.
func (s SessionList) Sessions() ([]SessionInfo, error) {
	var sessions []SessionInfo
	if err := json.Unmarshal(s.Raw, &sessions); err != nil {
		return nil, err
	}
	for _, item := range sessions {
		if _, err := rexid.ParseSession(item.ID); err != nil {
			return nil, err
		}
	}
	return sessions, nil
}
