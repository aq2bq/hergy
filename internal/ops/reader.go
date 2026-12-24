package ops

import (
	"context"
	"time"

	"github.com/aq2bq/hergy/internal/settings/environment"

	"github.com/aq2bq/hergy/internal/hqprogress"
	"github.com/aq2bq/hergy/internal/ops/internal/host"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/source"
)

// ReaderInput supplies one serve lifetime, its sources and clock.
type ReaderInput struct {
	Env      environment.Env
	Source   source.Reader
	Now      func() time.Time
	Context  context.Context
	Launches *hqprogress.Store
}

// NewReader builds the shared project, activity and operation reading.
func NewReader(in ReaderInput) *Reader {
	reader := in.Source
	if reader == nil {
		reader = source.Disk{}
	}
	r := newActivityReadWith(in.Env, reader, in.Launches)
	r.now = in.Now
	r.ctx = in.Context
	if store, err := staffingfile.Open(); err == nil {
		r.rex = host.WatchRex(r.context(), store)
	} else {
		r.rexErr = err
	}
	return r
}

// Close releases the serve subscription.
func (r *Reader) Close() {
	if r.rex != nil {
		r.rex.Close()
	}
}

func (r *Reader) context() context.Context {
	if r.ctx != nil {
		return r.ctx
	}
	return context.Background()
}

func openRex(ctx context.Context) (*host.RexReader, error) {
	store, err := staffingfile.Open()
	if err != nil {
		return nil, err
	}
	return host.OpenRex(ctx, store)
}

func (r *Reader) rexReader(ctx context.Context) (*host.RexReader, func(), error) {
	if r.rexErr != nil {
		return nil, nil, r.rexErr
	}
	if r.rex != nil {
		return r.rex, func() {}, nil
	}
	read, err := openRex(ctx)
	if err != nil {
		return nil, nil, err
	}
	return read, read.Close, nil
}
