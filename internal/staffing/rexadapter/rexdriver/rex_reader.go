package rexdriver

import (
	"context"
	"errors"
	"time"

	"github.com/aq2bq/hergy/internal/domain/name"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/rexclient/rexid"

	"github.com/aq2bq/hergy/internal/rexclient"
)

// RexReader owns the lifetime and request queue of a control subscription.
type RexReader struct {
	store         staffingfile.Store
	registrations *staffingfile.Registrations
	requests      chan rexReadRequest
	overflow      chan struct{}
	cancel        context.CancelFunc
	done          chan struct{}
	failure       error
}

type rexReadRequest struct {
	run    func(context.Context, *rexFeed) error
	result chan error
	ctx    context.Context
}

type rexReadSource struct {
	endpoint string
	session  rexid.Session
	watch    bool
}

// WatchRex maintains an observation for the lifetime of serve and reconnects after a loss.
func WatchRex(ctx context.Context, store staffingfile.Store) *RexReader {
	r, ready := newRexReader(ctx, store, rexReadSource{watch: true})
	timer := time.NewTimer(500 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-ready:
	case <-timer.C:
	}
	return r
}

// OpenRex observes Rex for one operation.
func OpenRex(ctx context.Context, store staffingfile.Store) (*RexReader, error) {
	r, ready := newRexReader(ctx, store, rexReadSource{})
	if err := <-ready; err != nil {
		r.Close()
		return nil, err
	}
	return r, nil
}

func newRexReader(ctx context.Context, store staffingfile.Store, source rexReadSource) (*RexReader, <-chan error) {
	ctx, cancel := context.WithCancel(ctx)
	r := &RexReader{store: store, registrations: store.Registrations(), requests: make(chan rexReadRequest, rexPendingLimit), overflow: make(chan struct{}, 1), cancel: cancel, done: make(chan struct{})}
	ready := make(chan error, 1)
	go r.loop(ctx, source, ready)
	return r, ready
}

// Close waits for the subscription and its receiver to stop.
func (r *RexReader) Close() {
	r.cancel()
	<-r.done
}

func (r *RexReader) loop(ctx context.Context, source rexReadSource, ready chan error) {
	defer close(r.done)
	for ctx.Err() == nil {
		f, err := source.attach(ctx)
		if err == nil && source.watch {
			err = r.initialize(ctx, f)
		}
		unavailable := err != nil
		if ready != nil {
			ready <- err
			ready = nil
		}
		if err == nil {
			err = r.serve(ctx, f)
		}
		if f != nil {
			f.control.Close()
			close(f.next)
		}
		if !source.watch {
			r.failure = err
			return
		}
		r.rejectPending(err)
		if unavailable && !r.reconnect(ctx, err) {
			break
		}
	}
	if ready != nil {
		ready <- ctx.Err()
	}
	r.failure = ctx.Err()
}

func (source *rexReadSource) attach(ctx context.Context) (*rexFeed, error) {
	if source.endpoint == "" {
		endpoint, err := rexclient.Endpoint(ctx)
		if err != nil {
			return nil, err
		}
		source.endpoint = endpoint
	}
	return attachRex(ctx, source.endpoint, source.session)
}

func (r *RexReader) initialize(ctx context.Context, f *rexFeed) error {
	runs, err := r.registrations.List()
	if err != nil {
		return err
	}
	f.track(runs)
	ctx, cancel := context.WithTimeout(ctx, rexclient.RequestTimeout)
	defer cancel()
	return f.settle(ctx, runs)
}

func (r *RexReader) reconnect(ctx context.Context, err error) bool {
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-timer.C:
			return true
		case request := <-r.requests:
			request.result <- err
		case <-r.overflow:
		}
	}
}

func (r *RexReader) rejectPending(err error) {
	for range len(r.requests) {
		(<-r.requests).result <- err
	}
}

func (r *RexReader) serve(ctx context.Context, f *rexFeed) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-f.control.Done():
			return f.control.ReceiveError()
		case <-r.overflow:
			return errors.New("Rex request queue overflow")
		case frame, ok := <-f.control.Frames():
			if !ok {
				return f.control.ReceiveError()
			}
			f.accept(frame)
			if f.failure != nil {
				return f.failure
			}
			if f.pending() {
				wait, cancel := context.WithTimeout(ctx, rexclient.RequestTimeout)
				err := f.settle(wait, nil)
				cancel()
				if err != nil {
					return err
				}
			}
		case request := <-r.requests:
			if request.ctx.Err() != nil {
				request.result <- request.ctx.Err()
				continue
			}
			if err := r.answer(ctx, f, request); err != nil {
				return err
			}
		}
	}
}

func (r *RexReader) answer(ctx context.Context, f *rexFeed, request rexReadRequest) error {
	wait, cancel := context.WithTimeout(ctx, rexclient.RequestTimeout)
	defer cancel()
	err := f.drain()
	if err == nil && f.pending() {
		err = f.settle(wait, nil)
	}
	if err != nil {
		request.result <- err
		return err
	}
	err = request.run(wait, f)
	select {
	case <-r.overflow:
		err := errors.New("Rex request queue overflow")
		request.result <- err
		return err
	default:
		request.result <- err
		return f.failure
	}
}

func (r *RexReader) ask(ctx context.Context, run func(context.Context, *rexFeed) error) error {
	request := rexReadRequest{run: run, result: make(chan error, 1), ctx: ctx}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-r.done:
		return r.failure
	case r.requests <- request:
	default:
		select {
		case r.overflow <- struct{}{}:
		default:
		}
		return errors.New("Rex request queue overflow")
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-request.result:
		return err
	case <-r.done:
		// Prefer the request's result when it caused the owner to exit.
		select {
		case err := <-request.result:
			return err
		default:
			return r.failure
		}
	}
}

func rexRead[T any](ctx context.Context, r *RexReader, run func(context.Context, *rexFeed) (T, error)) (T, error) {
	type result struct{ value T }
	out := make(chan result, 1)
	err := r.ask(ctx, func(ctx context.Context, f *rexFeed) error {
		value, err := run(ctx, f)
		out <- result{value}
		return err
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return (<-out).value, nil
}

// Layout reads registered placements and workspace order.
func (r *RexReader) Layout(ctx context.Context) (Layout, error) {
	return r.layout(ctx, r.registrations.List)
}

// InstanceLayout reads one registration and its placement.
func (r *RexReader) InstanceLayout(ctx context.Context, teamInstance name.InstanceName) (Layout, error) {
	return r.layout(ctx, func() ([]staffingfile.Reading, error) { return r.teamRun(teamInstance) })
}

func (r *RexReader) layout(ctx context.Context, read func() ([]staffingfile.Reading, error)) (Layout, error) {
	return rexRead(ctx, r, func(ctx context.Context, f *rexFeed) (Layout, error) {
		runs, err := read()
		if err != nil {
			return Layout{}, err
		}
		if err := f.settle(ctx, runs); err != nil {
			return Layout{}, err
		}
		return f.layout(runs), nil
	})
}

// All reads the layout and member observations for all registered runs.
func (r *RexReader) All(ctx context.Context) (Snapshot, error) {
	return r.observe(ctx, r.registrations.List, true)
}

// Instance reads one registered run and its members.
func (r *RexReader) Instance(ctx context.Context, teamInstance name.InstanceName) (Snapshot, error) {
	return r.observe(ctx, func() ([]staffingfile.Reading, error) { return r.teamRun(teamInstance) }, false)
}

func (r *RexReader) teamRun(teamInstance name.InstanceName) ([]staffingfile.Reading, error) {
	run, found, err := r.registrations.Read(teamInstance)
	if err != nil || !found {
		return nil, err
	}
	return []staffingfile.Reading{run}, nil
}

func (r *RexReader) observe(ctx context.Context, read func() ([]staffingfile.Reading, error), all bool) (Snapshot, error) {
	return rexRead(ctx, r, func(ctx context.Context, f *rexFeed) (Snapshot, error) {
		runs, err := read()
		if err != nil {
			return Snapshot{}, err
		}
		if all {
			clear(f.tracked)
		}
		f.track(runs)
		if err := f.settle(ctx, runs); err != nil {
			return Snapshot{}, err
		}
		return f.snapshot(runs), nil
	})
}

func (f *rexFeed) track(runs []staffingfile.Reading) {
	for _, run := range runs {
		f.tracked[run.Name().String()] = run
		for _, attempt := range run.RexAttempts() {
			key := rexBlockKey{run.Launch().Workspace.ID, attempt.BlockID}
			if block := f.blocks[key]; block != nil && block.err != nil && (f.session.String() == "" || !closedRexBlock(block.err)) {
				block.dirty |= rexclient.BlockChanged
			}
		}
	}
}
