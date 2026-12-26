package statefile

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
)

// Changes watches registrations, relations, and inboxes.
type Changes struct {
	watcher      *fsnotify.Watcher
	registration string
	relations    string
	dirs         []string
}

// WatchError reports a failure in the file subscription.
type WatchError struct{ error }

// WatchChanges subscribes before the caller reads the registration and inboxes.
func WatchChanges(registration string, dirs ...string) (*Changes, error) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	files := &Changes{watcher: watcher, registration: registration, dirs: dirs}
	if err := files.register(); err != nil {
		_ = files.Close()
		return nil, err
	}
	return files, nil
}

// WatchRelations also wakes the watcher when the relations file changes.
func (f *Changes) WatchRelations(path string) error {
	if err := f.watcher.Add(filepath.Dir(path)); err != nil {
		return err
	}
	f.relations = path
	return nil
}

// Close stops the file subscription.
func (f *Changes) Close() error { return f.watcher.Close() }

func (f *Changes) register() error {
	for _, dir := range f.dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		if err := f.watcher.Add(dir); err != nil {
			return err
		}
	}
	return f.watcher.Add(filepath.Dir(f.registration))
}

func (f *Changes) changed(event fsnotify.Event) bool {
	if event.Name == f.registration || event.Name == f.relations {
		return event.Op&(fsnotify.Create|fsnotify.Write|fsnotify.Rename|fsnotify.Remove) != 0
	}
	if filepath.Dir(event.Name) == filepath.Dir(f.registration) && filepath.Ext(event.Name) == ".json" &&
		!strings.HasPrefix(filepath.Base(event.Name), ".") && event.Op&(fsnotify.Remove|fsnotify.Rename) != 0 {
		// Older down commands remove the registration without writing relations.
		return true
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

// Wait returns for a file change, a Rex observation, or the next deadline.
func (f *Changes) Wait(ctx context.Context, next <-chan struct{}, deadline time.Time) error {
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
		case event, ok := <-f.watcher.Events:
			if !ok {
				return &WatchError{io.EOF}
			}
			if f.changed(event) {
				return nil
			}
		case err, ok := <-f.watcher.Errors:
			if !ok {
				return &WatchError{io.EOF}
			}
			if errors.Is(err, fsnotify.ErrEventOverflow) {
				return nil // rescan the durable notes and registration
			}
			return &WatchError{err}
		}
	}
}
