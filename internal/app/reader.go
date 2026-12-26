package app

import (
	"context"
	"time"

	"github.com/aq2bq/hergy/internal/settings/environment"

	"github.com/aq2bq/hergy/internal/display/hqprogress"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/source"
)

// Reader wires one serve lifetime to its Settings, Staffing and display readers.
type Reader struct {
	env environment.Env
	// now is the clock: a test places the moments with it. A serve built without
	// one reads the serve's own clock (serveClock).
	now func() time.Time
	// ctx ties operations started in headquarters to the serve lifetime.
	ctx context.Context
	hq  *hqRead
	// reader is how this reading opens the settings files: a serve hands it one
	// reading that holds each file under its version (d-e00b); a command uses
	// the disk as it always did.
	reader   source.Reader
	settings *environment.Readings

	builds *source.MemoTable[domainname.InstanceName, serveBuild]

	rex    *rexdriver.RexReader
	rexErr error
}

// newActivityReadWith is this reading over one reader: a serve hands every
// project the same version-keyed reader, so a file is opened once and read
// again only when it changed (d-e00b).
func newActivityReadWith(env environment.Env, reader source.Reader, launches *hqprogress.Store) *Reader {
	read := &Reader{env: env, reader: reader, settings: &environment.Readings{}}
	if _, ok := reader.(*source.Memo); ok {
		read.builds = &source.MemoTable[domainname.InstanceName, serveBuild]{}
	}
	read.hq = newHQRead(read, launches)
	return read
}

// envAt reads a project's Settings environment.
func (a *Reader) envAt(want domainplace.Project) (environment.Env, error) {
	return a.settings.At(a.env, want)
}

// fileReader is how this reading opens files: the reader it was built with, or
// the disk when a test built one without it.
func (a *Reader) fileReader() source.Reader {
	if a.reader == nil {
		return source.Disk{}
	}
	return a.reader
}

// clock is now, or the test's own clock.
func (a *Reader) clock() time.Time {
	if a.now == nil {
		return time.Now()
	}
	return a.now()
}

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
		r.rex = rexdriver.WatchRex(r.context(), store)
	} else {
		r.rexErr = err
	}
	return r
}

// Close releases the serve subscription.
func (a *Reader) Close() {
	if a.rex != nil {
		a.rex.Close()
	}
}

func (a *Reader) context() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

func openRex(ctx context.Context) (*rexdriver.RexReader, error) {
	store, err := staffingfile.Open()
	if err != nil {
		return nil, err
	}
	return rexdriver.OpenRex(ctx, store)
}

func (a *Reader) rexReader(ctx context.Context) (*rexdriver.RexReader, func(), error) {
	if a.rexErr != nil {
		return nil, nil, a.rexErr
	}
	if a.rex != nil {
		return a.rex, func() {}, nil
	}
	read, err := openRex(ctx)
	if err != nil {
		return nil, nil, err
	}
	return read, read.Close, nil
}
