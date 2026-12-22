package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/host/internal/rexcmd"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
)

// RexSessionRequest specifies the command and its initial session.
type RexSessionRequest = rexcmd.SessionRequest

// RexSessionResult reports the command’s exit status and any cleanup warning.
type RexSessionResult = rexcmd.SessionResult

// ErrRexSessionTaken reports a duplicate label on the selected server.
var ErrRexSessionTaken = rexcmd.ErrSessionTaken

type rexSessionInfo struct {
	ID    string `json:"session_id"`
	Label string
}

// StartRexSession starts a command and waits for it to finish.
func StartRexSession(ctx context.Context, req RexSessionRequest, preflight func() error) (RexSessionResult, error) {
	if req.Server != "" {
		return rexcmd.StartRemote(ctx, req, preflight)
	}
	if req.Label == "" || strings.HasPrefix(req.Label, "-") {
		return RexSessionResult{}, i18n.Errorf("error.flag_needs_value", "session")
	}
	if err := availableSession(ctx, req.Label, preflight); err != nil {
		return RexSessionResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return RexSessionResult{}, err
	}
	settle := context.WithoutCancel(ctx)
	id, block, err := createLocalSession(settle, req)
	if err != nil {
		if id.String() != "" {
			err = errors.Join(err, rexcmd.Destroy(settle, id.String()))
		}
		return RexSessionResult{}, err
	}
	return finishLocalSession(ctx, id, block, req.Output)
}

func availableSession(ctx context.Context, label string, preflight func() error) error {
	var result rexSessionList
	if err := rexQuery(ctx, "session.list", struct{}{}, &result); err != nil {
		return err
	}
	spaces, err := result.workspaces()
	if err != nil {
		return err
	}
	if slices.ContainsFunc(spaces, func(space terminal.Workspace) bool { return space.Label == label }) {
		return ErrRexSessionTaken
	}
	if preflight != nil {
		return preflight()
	}
	return nil
}

// CreateSession opens a local session for an HQ launch.
func CreateSession(ctx context.Context, label, dir string) (terminal.Workspace, error) {
	if label == "" || strings.HasPrefix(label, "-") {
		return terminal.Workspace{}, i18n.Errorf("error.flag_needs_value", "session")
	}
	data, err := rexcmd.NewSession(ctx, label, dir)
	if err != nil {
		return terminal.Workspace{}, err
	}
	var result rexSessionInfo
	if err := json.Unmarshal(data, &result); err != nil {
		return terminal.Workspace{}, err
	}
	if _, err := rexid.ParseSession(result.ID); err != nil {
		return terminal.Workspace{}, err
	}
	return terminal.Workspace{ID: result.ID, Label: label}, nil
}

func createLocalSession(ctx context.Context, req RexSessionRequest) (rexid.Session, rexid.Block, error) {
	raw, err := rexcmd.NewCommandSession(ctx, req)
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

func finishLocalSession(ctx context.Context, id rexid.Session, block rexid.Block, output func(string, bool)) (RexSessionResult, error) {
	code, waitErr := waitLocalSession(ctx, id, block)
	settle := context.WithoutCancel(ctx)
	driver := Rex{ctx: settle, session: id}
	screen, captureErr := driver.capture(block)
	failed := waitErr != nil || code != 0
	if output != nil {
		if failed {
			screen = localSessionTail(screen)
		}
		output(screen, failed)
	}
	if failed {
		return RexSessionResult{ExitCode: code}, errors.Join(waitErr, captureErr, rexcmd.Destroy(settle, id.String()))
	}
	return RexSessionResult{Warning: errors.Join(captureErr, rexcmd.CloseBlock(settle, id.String(), block.String()))}, nil
}

func waitLocalSession(ctx context.Context, id rexid.Session, block rexid.Block) (int, error) {
	endpoint, err := rexcmd.Endpoint(ctx)
	if err != nil {
		return 0, err
	}
	f, err := attachRex(ctx, endpoint, id)
	if err != nil {
		return 0, err
	}
	defer f.control.close()
	key := rexBlockKey{id.String(), block.String()}
	watched := &rexBlock{}
	f.blocks[key] = watched
	for {
		watched.dirty = 0
		var process rexProcess
		if err := f.blockCall(ctx, key, "process", struct{}{}, &process); err != nil {
			return 0, err
		}
		if process.LastExit != nil {
			return process.LastExit.Code, nil
		}
		for watched.dirty&rexProcessChanged == 0 {
			select {
			case <-ctx.Done():
				return 0, ctx.Err()
			case frame, ok := <-f.control.frames:
				if !ok {
					return 0, ErrUnbound
				}
				f.accept(frame)
				if f.failure != nil {
					return 0, f.failure
				}
			}
		}
	}
}

func localSessionTail(screen string) string {
	const lines = 30
	output := []byte(screen)
	start := len(bytes.TrimRight(output, "\n"))
	for range lines {
		start = bytes.LastIndexByte(output[:start], '\n')
		if start < 0 {
			return screen
		}
	}
	return screen[start+1:]
}
