package staffing

import (
	"context"
	"sync"
)

// OperationLocks reserves all team instances of a screen operation atomically.
// Its zero value is ready to use; release and cancellation are separate actions.
type OperationLocks struct {
	mu    sync.Mutex
	teams map[string]*teamOperation
}
type teamOperation struct{ cancel context.CancelFunc }

// OperationBusy identifies the team instance already reserved by another operation.
type OperationBusy struct{ Instance string }

func (e *OperationBusy) Error() string { return "team already has an operation: " + e.Instance }

// Acquire reserves the selected team instances until the returned release function runs.
func (l *OperationLocks) Acquire(ctx context.Context, names []string) (context.Context, func(), error) {
	if l == nil {
		return ctx, func() {}, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.teams == nil {
		l.teams = map[string]*teamOperation{}
	}
	for _, name := range names {
		if l.teams[name] != nil {
			return nil, nil, &OperationBusy{Instance: name}
		}
	}
	child, cancel := context.WithCancel(ctx)
	owner := &teamOperation{cancel: cancel}
	for _, name := range names {
		l.teams[name] = owner
	}
	return child, func() {
		cancel()
		l.mu.Lock()
		defer l.mu.Unlock()
		for _, name := range names {
			if l.teams[name] == owner {
				delete(l.teams, name)
			}
		}
	}, nil
}

// CancelInstance cancels the entire operation that includes this team instance.
func (l *OperationLocks) CancelInstance(name string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	owner := l.teams[name]
	l.mu.Unlock()
	if owner != nil {
		owner.cancel()
	}
}
