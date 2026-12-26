package rexdriver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/i18n"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/rexclient/rexid"

	"github.com/aq2bq/hergy/internal/rexclient"
)

// RexSessionRequest specifies the command and its initial session.
type RexSessionRequest = rexclient.SessionRequest

// RexSessionResult reports the command’s exit status and any cleanup warning.
type RexSessionResult = rexclient.SessionResult

// ErrRexSessionTaken reports a duplicate label on the selected server.
var ErrRexSessionTaken = rexclient.ErrSessionTaken

// StartRemoteRexSession starts the command on the selected Rex server.
func StartRemoteRexSession(ctx context.Context, req RexSessionRequest) (RexSessionResult, error) {
	if req.Label == "" || strings.HasPrefix(req.Label, "-") {
		return RexSessionResult{}, i18n.Errorf("error.flag_needs_value", "session")
	}
	return rexclient.StartRemote(ctx, req)
}

// LocalRexSession is a launch whose Rex session label was available.
type LocalRexSession struct {
	request RexSessionRequest
}

// CheckLocalRexSession reads Rex before the caller prepares the team instance.
func CheckLocalRexSession(ctx context.Context, req RexSessionRequest) (LocalRexSession, error) {
	if req.Label == "" || strings.HasPrefix(req.Label, "-") {
		return LocalRexSession{}, i18n.Errorf("error.flag_needs_value", "session")
	}
	var result rexclient.SessionList
	if err := rexQuery(ctx, "session.list", struct{}{}, &result); err != nil {
		return LocalRexSession{}, err
	}
	spaces, err := sessionWorkspaces(result)
	if err != nil {
		return LocalRexSession{}, err
	}
	if slices.ContainsFunc(spaces, func(space staffingrex.Workspace) bool { return space.Label == req.Label }) {
		return LocalRexSession{}, ErrRexSessionTaken
	}
	return LocalRexSession{request: req}, nil
}

// Start creates the checked local session and waits for the command.
func (s LocalRexSession) Start(ctx context.Context) (RexSessionResult, error) {
	req := s.request
	if req.Label == "" {
		return RexSessionResult{}, i18n.Errorf("error.flag_needs_value", "session")
	}
	if err := ctx.Err(); err != nil {
		return RexSessionResult{}, err
	}
	settle := context.WithoutCancel(ctx)
	id, block, err := createLocalSession(settle, req)
	if err != nil {
		if id.String() != "" {
			err = errors.Join(err, rexclient.Destroy(settle, id.String()))
		}
		return RexSessionResult{}, err
	}
	return finishLocalSession(ctx, id, block, req.Output)
}

// CreateSession opens a local session for an HQ launch.
func CreateSession(ctx context.Context, label, dir string) (staffingrex.Workspace, error) {
	if label == "" || strings.HasPrefix(label, "-") {
		return staffingrex.Workspace{}, i18n.Errorf("error.flag_needs_value", "session")
	}
	data, err := rexclient.NewSession(ctx, label, dir)
	if err != nil {
		return staffingrex.Workspace{}, err
	}
	var result rexclient.SessionInfo
	if err := json.Unmarshal(data, &result); err != nil {
		return staffingrex.Workspace{}, err
	}
	if _, err := rexid.ParseSession(result.ID); err != nil {
		return staffingrex.Workspace{}, err
	}
	return staffingrex.Workspace{ID: result.ID, Label: label}, nil
}

func createLocalSession(ctx context.Context, req RexSessionRequest) (rexid.Session, rexid.Block, error) {
	raw, err := rexclient.NewCommandSession(ctx, req)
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
		return RexSessionResult{ExitCode: code}, errors.Join(waitErr, captureErr, rexclient.Destroy(settle, id.String()))
	}
	return RexSessionResult{Warning: errors.Join(captureErr, rexclient.CloseBlock(settle, id.String(), block.String()))}, nil
}

func waitLocalSession(ctx context.Context, id rexid.Session, block rexid.Block) (int, error) {
	endpoint, err := rexclient.Endpoint(ctx)
	if err != nil {
		return 0, err
	}
	f, err := attachRex(ctx, endpoint, id)
	if err != nil {
		return 0, err
	}
	defer f.control.Close()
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
		for watched.dirty&rexclient.ProcessChanged == 0 {
			select {
			case <-ctx.Done():
				return 0, ctx.Err()
			case frame, ok := <-f.control.Frames():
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
