package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
)

const (
	rexPendingLimit = 64
	terminalMethod  = "com.superlogical.terminal."
)

type rexFeed struct {
	control      *rexControl
	instance     string
	instanceRead bool
	session      rexid.Session
	failure      error
	next         chan struct{}
	listDirty    bool
	workspaces   []terminal.Workspace
	views        map[string]*rexSessionView
	blocks       map[rexBlockKey]*rexBlock
	version      uint64
	tracked      map[string]runningstate.State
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
	reply, err := f.control.call(ctx, method, input, result, nil)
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
	for _, event := range reply.early {
		f.apply(event)
	}
	return f.failure
}

func (f *rexFeed) accept(frame rexFrame) {
	if frame.Type != "event" {
		f.failure = fmt.Errorf("unexpected Rex frame type %q", frame.Type)
		return
	}
	f.apply(frame.event)
}

func (f *rexFeed) apply(event rexEvent) {
	if f.failure != nil {
		return
	}
	id := event.session
	switch event.kind {
	case rexIgnored:
		return
	case rexDropped:
		f.failure = errors.New("Rex event: event_dropped")
	case rexSessionDestroyed:
		if f.session.String() == id {
			f.failure = errors.New("Rex event: session_destroyed")
			return
		}
		delete(f.views, id)
		f.forSessionBlocks(id, func(key rexBlockKey, _ *rexBlock) { delete(f.blocks, key) })
		f.listDirty = true
		f.signal()
	case rexSessionsChanged:
		if f.session.String() == "" {
			f.listDirty = true
			f.signal()
		}
	case rexViewChanged:
		f.invalidateView(id, event.revision)
	case rexTerminalChanged:
		if block := f.blocks[rexBlockKey{id, event.block}]; block != nil {
			block.dirty |= event.change
			f.bump(block)
			f.signal()
		}
	}
}

func (f *rexFeed) forSessionBlocks(id string, fn func(rexBlockKey, *rexBlock)) {
	for key, block := range f.blocks {
		if key.session == id {
			fn(key, block)
		}
	}
}

func (f *rexFeed) invalidateView(session string, revision uint64) {
	view := f.views[session]
	if view != nil && revision > max(view.view.Revision, view.revision) {
		view.revision = revision
		f.forSessionBlocks(session, func(_ rexBlockKey, block *rexBlock) { f.bump(block) })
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
		f.accept(<-f.control.frames)
	}
	select {
	case <-f.control.done:
		f.failure = f.control.readErr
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
