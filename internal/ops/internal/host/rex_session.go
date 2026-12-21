package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/rexcli"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
)

// RexSessionRequest is a command to run in the first block of a new session.
type RexSessionRequest struct {
	Label, Server, Dir string
	Command, Env       []string
	Output             func(string, bool)
}

// RexSessionResult carries the terminal output and the command's own status.
type RexSessionResult struct {
	ExitCode int
	Warning  error
}

// ErrRexSessionTaken reports a matching label on the selected Rex server.
var ErrRexSessionTaken = errors.New("rex session label taken")

// StartRexSession creates a session on the selected server and waits for the
// command in its initial block. A failed start closes the session it created.
func StartRexSession(ctx context.Context, req RexSessionRequest, preflight func() error) (RexSessionResult, error) {
	return startRexSession(ctx, rexcli.Run, req, preflight)
}

func startRexSession(ctx context.Context, run rexCommand, req RexSessionRequest, preflight func() error) (RexSessionResult, error) {
	if req.Label == "" || strings.HasPrefix(req.Label, "-") {
		return RexSessionResult{}, i18n.Errorf("error.flag_needs_value", "session")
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
		return RexSessionResult{}, err
	}
	for _, session := range list {
		if session.Label == req.Label {
			return RexSessionResult{}, ErrRexSessionTaken
		}
	}
	if preflight != nil {
		if err := preflight(); err != nil {
			return RexSessionResult{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return RexSessionResult{}, err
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
		return RexSessionResult{}, err
	}
	return waitRexSession(ctx, call, id, block, req.Output)
}

type rexCall func(context.Context, ...string) ([]byte, error)

type rexSessionInfo struct {
	ID    string `json:"session_id"`
	Label string
}

func rexSessions(ctx context.Context, call rexCall) ([]rexSessionInfo, error) {
	raw, err := call(ctx, "ls", "--json")
	if err != nil {
		return nil, err
	}
	var list struct {
		Sessions []rexSessionInfo
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	if list.Sessions == nil {
		return nil, ErrUnbound
	}
	return list.Sessions, nil
}

// Sessions lists the local Rex server's sessions.
func Sessions(ctx context.Context) ([]terminal.Workspace, error) {
	list, err := rexSessions(ctx, func(ctx context.Context, args ...string) ([]byte, error) {
		return rexcli.Run(ctx, nil, args...)
	})
	if err != nil {
		return nil, err
	}
	out := make([]terminal.Workspace, 0, len(list))
	for _, item := range list {
		if _, err := rexid.ParseSession(item.ID); err != nil {
			return nil, err
		}
		out = append(out, terminal.Workspace{ID: item.ID, Label: item.Label})
	}
	return out, nil
}

// CreateSession opens a local Rex session for an HQ launch.
func CreateSession(ctx context.Context, label, dir string) (terminal.Workspace, error) {
	if label == "" || strings.HasPrefix(label, "-") {
		return terminal.Workspace{}, i18n.Errorf("error.flag_needs_value", "session")
	}
	result, err := rexJSON[rexSessionInfo](ctx, rexcli.Run, nil, "new", label, "--cwd", dir, "--json")
	if err != nil {
		return terminal.Workspace{}, err
	}
	if _, err := rexid.ParseSession(result.ID); err != nil {
		return terminal.Workspace{}, err
	}
	return terminal.Workspace{ID: result.ID, Label: label}, nil
}

func createRexSession(ctx context.Context, call rexCall, req RexSessionRequest) (rexid.Session, rexid.Block, error) {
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
		return id, rexid.Block{}, ErrUnbound
	}
	block, err := rexid.ParseBlock(layout.Windows[0].Blocks[0])
	return id, block, err
}

func waitRexSession(ctx context.Context, call rexCall, id rexid.Session, block rexid.Block, output func(string, bool)) (RexSessionResult, error) {
	raw, waitErr := call(ctx, "wait", "--json", "-s", id.String(), block.String())
	var exit struct {
		Code *int `json:"exit_code"`
	}
	// Rex returns the command's nonzero exit status as its own. The JSON
	// payload distinguishes that exit from Rex's usage and connection errors.
	code := 0
	if err := json.Unmarshal(raw, &exit); err != nil || exit.Code == nil {
		if waitErr == nil {
			waitErr = errors.Join(ErrUnbound, err)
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
		return RexSessionResult{ExitCode: code}, errors.Join(waitErr, captureErr, closeErr)
	}
	_, closeErr := call(settle, "block", "close", "-s", id.String(), block.String())
	return RexSessionResult{Warning: errors.Join(captureErr, closeErr)}, nil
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
