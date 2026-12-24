package ops

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/host"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/team"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
	"github.com/aq2bq/hergy/internal/ops/internal/turns"
	"github.com/fsnotify/fsnotify"
)

func (w *turnWatcher) watchRex(ctx context.Context, bound *host.Rex) error {
	store, err := runningstate.Open()
	if err != nil {
		return err
	}
	files, err := watchTurnFiles(store.Path(w.team), w.signals, w.tells)
	if err != nil {
		return err
	}
	defer func() { _ = files.Close() }()
	endpoint, err := host.RexTurnEndpoint(ctx)
	if err != nil {
		return err
	}
	return w.reconnectRex(ctx, files, func(ctx context.Context) (*host.RexTurnFeed, error) {
		return bound.TurnFeed(ctx, endpoint)
	})
}

// Reconnect leaves the notes on disk while Rex is unavailable. Each new feed
// reads the roster and notes from scratch before advancing the turn.
func (w *turnWatcher) reconnectRex(ctx context.Context, files *turnFiles, open func(context.Context) (*host.RexTurnFeed, error)) error {
	for {
		feed, err := open(ctx)
		if err == nil {
			err = w.runRexFeed(ctx, files, feed)
			feed.Close()
		}
		if ctx.Err() != nil || errors.Is(err, runningstate.ErrRunChanged) {
			return nil
		}
		if _, ok := errors.AsType[*turnFileError](err); ok {
			return err
		}
		if w.recovery != nil {
			err = errors.Join(err, w.recovery.interrupted(w.team, w.generation))
		}
		fmt.Fprint(w.out, i18n.Tf("turns.read_error", "Rex", err.Error()))
		w.band.failed(err.Error())
		w.draw()
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
	}
}

func (w *turnWatcher) runRexFeed(ctx context.Context, files *turnFiles, feed *host.RexTurnFeed) error {
	for {
		snapshot, next, err := feed.CurrentWithRecovery(ctx)
		if err != nil {
			return err
		}
		w.read = func() ([]team.Tab, []terminal.Agent, bool, error) {
			return teamTabs(snapshot.Tabs, snapshot.Agents, snapshot.Panes), snapshot.Agents, true, nil
		}
		deadline := time.Time{}
		if w.recovery != nil {
			if err := w.recovery.step(ctx, snapshot, w.clock(), w.sessions); err != nil {
				fmt.Fprint(w.out, i18n.Tf("turns.read_error", "Rex", err.Error()))
			}
			deadline = w.recovery.next
		}
		w.tick()
		if err := files.wait(ctx, next, earlierDeadline(w.nextTurnDeadline(), deadline)); err != nil {
			return err
		}
	}
}

// The cached observations can reach either grace deadline while Rex and the
// notes stay quiet.
func (w *turnWatcher) nextTurnDeadline() time.Time {
	var first time.Time
	for _, rest := range w.state.Rested {
		at := rest.At.Add(turns.OpenGrace)
		if first.IsZero() || at.Before(first) {
			first = at
		}
	}
	for _, stop := range w.state.Waiting {
		at := stop.At.Add(turns.SignalGrace)
		if first.IsZero() || at.Before(first) {
			first = at
		}
	}
	return first
}

type turnFiles struct {
	*fsnotify.Watcher
	registration string
	dirs         []string
}

type turnFileError struct{ error }

func watchTurnFiles(registration string, dirs ...string) (*turnFiles, error) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	files := &turnFiles{Watcher: watcher, registration: registration, dirs: dirs}
	if err := files.register(); err != nil {
		_ = files.Close()
		return nil, err
	}
	return files, nil
}

func (f *turnFiles) register() error {
	for _, dir := range f.dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		if err := f.Add(dir); err != nil {
			return err
		}
	}
	return f.Add(filepath.Dir(f.registration))
}

func (f *turnFiles) changed(event fsnotify.Event) bool {
	if event.Name == f.registration {
		return event.Op&(fsnotify.Create|fsnotify.Write|fsnotify.Rename|fsnotify.Remove) != 0
	}
	if !event.Has(fsnotify.Create) || filepath.Ext(event.Name) != ".json" {
		return false
	}
	for _, dir := range f.dirs {
		if filepath.Dir(event.Name) == dir && filepath.Base(event.Name)[0] != '.' {
			return true
		}
	}
	return false
}

func (f *turnFiles) wait(ctx context.Context, next <-chan struct{}, deadline time.Time) error {
	var due <-chan time.Time
	if !deadline.IsZero() {
		timer := time.NewTimer(time.Until(deadline))
		defer timer.Stop()
		due = timer.C
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-due:
			return nil
		case <-next:
			return nil
		case event, ok := <-f.Events:
			if !ok {
				return &turnFileError{io.EOF}
			}
			if f.changed(event) {
				return nil
			}
		case err, ok := <-f.Errors:
			if !ok {
				return &turnFileError{io.EOF}
			}
			if errors.Is(err, fsnotify.ErrEventOverflow) {
				return nil // rescan the durable notes and registration
			}
			return &turnFileError{err}
		}
	}
}
