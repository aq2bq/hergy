package rexdriver

import (
	"context"
	"errors"
	"fmt"

	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
)

const (
	rexPendingLimit = 64
	terminalMethod  = rexclient.TerminalMethod
)

type rexFeed struct {
	control       *rexclient.Control
	instance      string
	instanceRead  bool
	session       rexid.Session
	failure       error
	next          chan struct{}
	listDirty     bool
	workspaces    []staffingrex.Workspace
	views         map[string]*rexSessionView
	blocks        map[rexBlockKey]*rexBlock
	cleanupBlocks map[rexBlockKey]bool
	version       uint64
	tracked       map[string]staffingfile.Reading
}

type rexSessionView struct {
	view     rexView
	revision uint64
	verify   bool
	err      error
}

type rexBlockKey struct{ session, block string }
type rexBlock struct {
	run         staffingfile.Reading
	attempt     staffingfile.RexAttempt
	process     rexProcess
	processRead bool
	status      rexStatus
	dirty       rexclient.BlockChange
	version     uint64
	err         error
}

func sessionWorkspaces(result rexclient.SessionList) ([]staffingrex.Workspace, error) {
	sessions, err := result.Sessions()
	if err != nil {
		return nil, err
	}
	out := make([]staffingrex.Workspace, 0, len(sessions))
	for _, item := range sessions {
		out = append(out, staffingrex.Workspace{ID: item.ID, Label: item.Label})
	}
	return out, nil
}

func attachRex(ctx context.Context, endpoint string, session rexid.Session) (*rexFeed, error) {
	control, err := rexclient.OpenControl(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	f := &rexFeed{control: control, session: session, next: make(chan struct{}), views: map[string]*rexSessionView{}, blocks: map[rexBlockKey]*rexBlock{}, tracked: map[string]staffingfile.Reading{}}
	if err := f.attach(ctx); err != nil {
		control.Close()
		return nil, err
	}
	return f, nil
}

func (f *rexFeed) attach(ctx context.Context) error {
	var all rexclient.SessionList
	var one struct{ View rexView }
	var result any = &all
	if id := f.session.String(); id != "" {
		result = &one
	}
	early, err := f.control.Attach(ctx, f.session.String(), result)
	if err != nil {
		return err
	}
	if id := f.session.String(); id != "" {
		if err := one.View.validate(f.session); err != nil {
			return err
		}
		f.views[id] = &rexSessionView{view: one.View}
		f.workspaces = []staffingrex.Workspace{{ID: id, Label: one.View.Label}}
	} else {
		f.workspaces, err = sessionWorkspaces(all)
		if err != nil {
			return err
		}
	}
	for _, event := range early {
		f.apply(event)
	}
	return f.failure
}

func (f *rexFeed) accept(frame rexclient.Frame) {
	if frame.Type != "event" {
		f.failure = fmt.Errorf("unexpected Rex frame type %q", frame.Type)
		return
	}
	f.apply(frame.Event)
}

func (f *rexFeed) apply(event rexclient.Event) {
	if f.failure != nil {
		return
	}
	switch detail := event.Detail.(type) {
	case rexclient.EventDropped:
		f.failure = errors.New("Rex event: event_dropped")
	case rexclient.SessionDestroyed:
		id := detail.Session
		if f.session.String() == id {
			f.failure = errors.New("Rex event: session_destroyed")
			return
		}
		delete(f.views, id)
		f.forSessionBlocks(id, func(key rexBlockKey, _ *rexBlock) { delete(f.blocks, key) })
		f.listDirty = true
		f.signal()
	case rexclient.SessionsChanged:
		if f.session.String() == "" {
			f.listDirty = true
			f.signal()
		}
	case rexclient.ViewChanged:
		f.invalidateView(detail.Session, detail.Revision)
	case rexclient.TerminalChanged:
		key := rexBlockKey{detail.Session, detail.Block}
		if block := f.blocks[key]; block != nil {
			block.dirty |= detail.Change
			f.bump(block)
			f.signal()
		} else if f.cleanupBlocks[key] {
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
	for range len(f.control.Frames()) {
		f.accept(<-f.control.Frames())
	}
	select {
	case <-f.control.Done():
		f.failure = f.control.ReceiveError()
		return f.failure
	default:
		return f.failure
	}
}

func (f *rexFeed) call(ctx context.Context, method string, input, out any) error {
	_, err := f.control.Call(ctx, method, input, out, f.apply)
	var api *rexclient.APIError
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
	return rexclient.BlockCall(func(method string, args, out any) error {
		return f.call(ctx, method, args, out)
	}, key.session, key.block, method, args, out)
}
