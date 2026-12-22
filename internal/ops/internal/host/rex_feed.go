package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
)

const (
	rexPendingLimit = 64
	terminalMethod  = "com.superlogical.terminal."
)

type rexFeed struct {
	control    *rexControl
	session    rexid.Session
	seq        uint64
	failure    error
	next       chan struct{}
	listDirty  bool
	workspaces []terminal.Workspace
	views      map[string]*rexSessionView
	blocks     map[rexBlockKey]*rexBlock
	version    uint64
	tracked    map[string]runningstate.State
}

type rexSessionView struct {
	view     rexView
	revision uint64
	verify   bool
	err      error
}

type rexBlockKey struct{ session, block string }
type rexBlockChange uint8

const (
	rexStatusChanged rexBlockChange = 1 << iota
	rexProcessChanged
	rexBlockChanged = rexProcessChanged | rexStatusChanged
)

type rexBlock struct {
	run     runningstate.State
	attempt runningstate.RexAttempt
	process rexProcess
	status  rexStatus
	dirty   rexBlockChange
	version uint64
	err     error
}

type rexSessionList struct {
	Sessions json.RawMessage
}

func (s rexSessionList) workspaces() ([]terminal.Workspace, error) {
	var sessions []rexSessionInfo
	if err := json.Unmarshal(s.Sessions, &sessions); err != nil {
		return nil, err
	}
	out := make([]terminal.Workspace, 0, len(sessions))
	for _, item := range sessions {
		if _, err := rexid.ParseSession(item.ID); err != nil {
			return nil, err
		}
		out = append(out, terminal.Workspace{ID: item.ID, Label: item.Label})
	}
	return out, nil
}

func attachRex(ctx context.Context, endpoint string, session rexid.Session) (*rexFeed, error) {
	control, err := openRexControl(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	f := &rexFeed{control: control, session: session, next: make(chan struct{}), views: map[string]*rexSessionView{}, blocks: map[rexBlockKey]*rexBlock{}, tracked: map[string]runningstate.State{}}
	if err := f.attach(ctx); err != nil {
		control.close()
		return nil, err
	}
	return f, nil
}

func (f *rexFeed) attach(ctx context.Context) error {
	method := "session.attach_all"
	input := map[string]string{"event_scope": "all"}
	var all rexSessionList
	var one struct{ View rexView }
	var result any = &all
	if id := f.session.String(); id != "" {
		method, input, result = "session.attach", rexSessionInput(id), &one
	}
	var early []rexFrame
	floor, err := f.control.call(ctx, method, input, result, func(frame rexFrame) {
		if len(early) == rexPendingLimit {
			f.failure = errors.New("Rex subscription overflow")
			return
		}
		early = append(early, frame)
	})
	if err != nil {
		return err
	}
	if id := f.session.String(); id != "" {
		if err := one.View.validate(f.session); err != nil {
			return err
		}
		f.views[id] = &rexSessionView{view: one.View}
		f.workspaces = []terminal.Workspace{{ID: id, Label: one.View.Label}}
	} else {
		f.workspaces, err = all.workspaces()
		if err != nil {
			return err
		}
	}
	f.seq = floor
	for _, frame := range early {
		if frame.Seq > floor {
			f.apply(frame)
		}
	}
	return f.failure
}

type rexEventBody struct {
	Type    string
	Payload struct {
		SessionID string `json:"session_id"`
		Event     struct {
			Type    string
			Payload struct {
				Revision uint64
				BlockID  string `json:"block_id"`
				Creator  string `json:"creator_name"`
				Name     string
			}
		}
	}
}

func (f *rexFeed) apply(frame rexFrame) {
	if f.failure != nil {
		return
	}
	if frame.Type != "event" || frame.Seq != f.seq+1 {
		f.failure = fmt.Errorf("Rex event sequence: expected %d, received %d", f.seq+1, frame.Seq)
		return
	}
	f.seq = frame.Seq
	var event rexEventBody
	if err := json.Unmarshal(frame.Payload, &event); err != nil {
		f.failure = err
		return
	}
	id := event.Payload.SessionID
	switch event.Type {
	case "event_dropped":
		f.failure = errors.New("Rex event: " + event.Type)
	case "session_destroyed":
		if f.session.String() == id {
			f.failure = errors.New("Rex event: " + event.Type)
			return
		}
		delete(f.views, id)
		f.forSessionBlocks(id, func(key rexBlockKey, _ *rexBlock) { delete(f.blocks, key) })
		f.listDirty = true
		f.signal()
	case "session_created", "session_moved", "session_label_changed":
		if f.session.String() == "" {
			f.listDirty = true
			f.signal()
		}
	case "session_event":
		f.sessionEvent(id, event)
	}
}

func (f *rexFeed) forSessionBlocks(id string, fn func(rexBlockKey, *rexBlock)) {
	for key, block := range f.blocks {
		if key.session == id {
			fn(key, block)
		}
	}
}

func (f *rexFeed) sessionEvent(id string, event rexEventBody) {
	change := event.Payload.Event
	p := change.Payload
	switch change.Type {
	case "session_view_changed":
		view := f.views[id]
		if view != nil && p.Revision > max(view.view.Revision, view.revision) {
			view.revision = p.Revision
			f.forSessionBlocks(id, func(_ rexBlockKey, block *rexBlock) { f.bump(block) })
			f.signal()
		}
	case "block_event":
		block := f.blocks[rexBlockKey{id, p.BlockID}]
		if block == nil || p.Creator != "com.superlogical.terminal" {
			return
		}
		switch p.Name {
		case "process_changed", "child_exited":
			block.dirty |= rexBlockChanged
		case "program_status_changed", "program_status_removed":
			block.dirty |= rexStatusChanged
		default:
			return
		}
		f.bump(block)
		f.signal()
	}
}

func (f *rexFeed) signal() {
	close(f.next)
	f.next = make(chan struct{})
}

func (f *rexFeed) bump(block *rexBlock) {
	f.version++
	block.version = f.version
}

func (f *rexFeed) drain() error {
	for range len(f.control.frames) {
		f.apply(<-f.control.frames)
	}
	select {
	case <-f.control.done:
		f.failure = io.EOF
		return f.failure
	default:
		return f.failure
	}
}

func (f *rexFeed) call(ctx context.Context, method string, input, out any) error {
	_, err := f.control.call(ctx, method, input, out, f.apply)
	var api *rexAPIError
	if err != nil && !errors.As(err, &api) {
		f.failure = err
	}
	if f.failure != nil {
		return f.failure
	}
	return err
}

func rexSessionInput(id string) map[string]string {
	return map[string]string{"session_id": id}
}

func (f *rexFeed) blockCall(ctx context.Context, key rexBlockKey, method string, args, out any) error {
	return f.call(ctx, terminalMethod+method, map[string]any{"session_id": key.session, "block_id": key.block, "args": args}, out)
}
