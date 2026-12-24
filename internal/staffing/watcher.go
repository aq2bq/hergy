package staffing

// WatcherRef identifies one request to place the launch's watcher pane.
type WatcherRef string

// WatcherPlacement records the watcher request and its pane once placed.
type WatcherPlacement struct {
	Ref    WatcherRef
	Label  string
	Pane   PaneRef
	Window string
}

// Watcher returns the launch's watcher registration.
func (l *Launch) Watcher() (WatcherPlacement, bool) {
	watcher := l.registration.Watcher
	return watcher, watcher.Ref != ""
}

// StageWatcher registers a request before the terminal places the watcher.
func (l *Launch) StageWatcher(label string, ref WatcherRef) error {
	if ref == "" || l.registration.Watcher.Ref != "" || l.registration.Invocations[label].ID != "" {
		return ErrRunChanged
	}
	l.registration.Watcher = WatcherPlacement{Ref: ref, Label: label}
	return nil
}

// PlaceWatcher records the pane returned for the matching watcher request.
func (l *Launch) PlaceWatcher(ref WatcherRef, pane PaneRef, window string) error {
	watcher := l.registration.Watcher
	if ref == "" || watcher.Ref != ref {
		return ErrRunChanged
	}
	watcher.Pane, watcher.Window = pane, window
	l.registration.Watcher = watcher
	return nil
}

// CancelWatcher clears a request that did not place a pane.
func (l *Launch) CancelWatcher(ref WatcherRef) error {
	watcher := l.registration.Watcher
	if ref == "" || watcher.Ref != ref || watcher.Pane != "" {
		return ErrRunChanged
	}
	l.registration.Watcher = WatcherPlacement{}
	return nil
}
