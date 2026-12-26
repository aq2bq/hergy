package hqprogress

import (
	"fmt"
	"slices"
	"sync"
	"time"
)

// Store holds the operations started during one Web UI lifetime. Its zero value is empty.
type Store struct {
	mu    sync.Mutex
	ops   map[string]*Operation
	order []string
	seq   int
}

// Operation holds one accepted start or apply and the context that cancels it.
type Operation struct {
	mu            sync.Mutex
	launch        Launch
	teamInstances []string
	cancel        func()
	finished      time.Time
}

// Start assigns the operation's ID and makes its initial progress available to pollers.
func (s *Store) Start(launch Launch, teamInstances []string, cancel func(), initialStep string) *Operation {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	launch.ID = fmt.Sprintf("l-%d", s.seq)
	op := &Operation{launch: launch, teamInstances: slices.Clone(teamInstances), cancel: cancel}
	if initialStep != "" {
		op.step("stage", initialStep)
	}
	if s.ops == nil {
		s.ops = make(map[string]*Operation)
	}
	s.ops[launch.ID] = op
	s.order = append(s.order, launch.ID)
	s.forgetOld()
	return op
}

func (s *Store) forgetOld() {
	cut := time.Now().Add(-10 * time.Minute)
	kept := s.order[:0]
	for _, id := range s.order {
		op := s.ops[id]
		op.mu.Lock()
		old := !op.finished.IsZero() && op.finished.Before(cut)
		op.mu.Unlock()
		if old {
			delete(s.ops, id)
			continue
		}
		kept = append(kept, id)
	}
	s.order = kept
}

func (s *Store) find(id string) *Operation {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ops[id]
}

// State returns the latest progress for a launch ID.
func (s *Store) State(id string) (Launch, bool) {
	op := s.find(id)
	if op == nil {
		return Launch{}, false
	}
	return op.Snapshot(), true
}

// Cancel stops waiting for startup and leaves the placed panes available for down.
func (s *Store) Cancel(id string) (Launch, bool) {
	op := s.find(id)
	if op == nil {
		return Launch{}, false
	}
	op.mu.Lock()
	defer op.mu.Unlock()
	if op.active() {
		op.cancelAt(time.Now)
	}
	return op.snapshot(), true
}

// CancelInstance cancels active starts and applies that include team instance.
func (s *Store) CancelInstance(teamInstance string, now func() time.Time) {
	if now == nil {
		now = time.Now
	}
	s.visit(func(op *Operation) {
		if op.activeFor(teamInstance) {
			op.cancelAt(now)
		}
	})
}

// ActiveInstance finds the first active operation including team instance.
func (s *Store) ActiveInstance(teamInstance string) (string, bool) {
	var id string
	s.visit(func(op *Operation) {
		if id == "" && op.activeFor(teamInstance) {
			id = op.launch.ID
		}
	})
	return id, id != ""
}

func (op *Operation) active() bool {
	return op.launch.Phase == "starting" || op.launch.Phase == "awaiting"
}

func (op *Operation) activeFor(teamInstance string) bool {
	return op.active() && (op.launch.Instance == teamInstance || slices.Contains(op.teamInstances, teamInstance))
}

func (op *Operation) cancelAt(now func() time.Time) {
	if op.cancel != nil {
		op.cancel()
	}
	op.setFinished("cancelled", now())
}

// visit runs the callback under the store and operation locks.
func (s *Store) visit(visit func(*Operation)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range s.order {
		op := s.ops[id]
		op.mu.Lock()
		visit(op)
		op.mu.Unlock()
	}
}

// Snapshot returns the operation as polling sees it.
func (op *Operation) Snapshot() Launch {
	op.mu.Lock()
	defer op.mu.Unlock()
	return op.snapshot()
}

func (op *Operation) snapshot() Launch {
	out := op.launch
	out.Steps = append([]Step{}, op.launch.Steps...)
	return out
}

// Update projects a progress event while the operation is still active.
func (op *Operation) Update(update func(*Launch, func(string, string))) {
	op.mu.Lock()
	defer op.mu.Unlock()
	switch op.launch.Phase {
	case "cancelled", "done", "failed":
		return
	}
	update(&op.launch, op.step)
}

// AddStep records the member operation reported by apply.
func (op *Operation) AddStep(kind, text string) {
	op.mu.Lock()
	defer op.mu.Unlock()
	op.step(kind, text)
}

func (op *Operation) step(kind, text string) {
	if count := len(op.launch.Steps); count > 0 && op.launch.Steps[count-1].Text == text {
		return
	}
	op.launch.Steps = append(op.launch.Steps, Step{At: time.Now().Format(time.RFC3339), Kind: kind, Text: text})
}

// Finish records the final result unless the user already cancelled it.
func (op *Operation) Finish(phase, reason string, doneText func(Launch) string) {
	op.mu.Lock()
	defer op.mu.Unlock()
	if op.launch.Phase == "cancelled" {
		return
	}
	op.launch.Error = reason
	op.setFinished(phase, time.Now())
	if phase == "done" {
		op.step("done", doneText(op.launch))
	}
}

func (op *Operation) setFinished(phase string, at time.Time) {
	op.launch.Phase = phase
	op.launch.Waiting = nil
	op.finished = at
}
