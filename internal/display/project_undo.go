package display

import "sync"

// ProjectUndo remembers the config lines removed through one headquarters.
type ProjectUndo struct {
	mu      sync.Mutex
	removed map[string]projectRemoval
}

type projectRemoval struct {
	at    int
	lines []string
}

// Remember keeps the removed lines at their original position.
func (u *ProjectUndo) Remember(path string, at int, lines []string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.removed == nil {
		u.removed = make(map[string]projectRemoval)
	}
	u.removed[path] = projectRemoval{at: at, lines: lines}
}

// Take returns the original lines once, if the undo request matches the position.
func (u *ProjectUndo) Take(path string, at int) ([]string, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	removed, ok := u.removed[path]
	if !ok || removed.at != at {
		return nil, false
	}
	delete(u.removed, path)
	return removed.lines, true
}
