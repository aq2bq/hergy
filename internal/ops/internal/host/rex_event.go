package host

import (
	"errors"
	"fmt"
	"slices"
)

type rexEventKind uint8

const (
	rexIgnored rexEventKind = iota
	rexDropped
	rexSessionDestroyed
	rexSessionsChanged
	rexViewChanged
	rexTerminalChanged
)

type rexEvent struct {
	kind           rexEventKind
	seq            uint64
	session, block string
	revision       uint64
	change         rexBlockChange
}

type rexEventBody struct {
	Type    string
	Payload struct {
		SessionID string `json:"session_id"`
		Event     struct {
			Type    string
			Payload struct {
				Revision uint64
				BlockID  string `json:"block_id"`
				Creator  string `json:"creator_name"`
				Name     string
			}
		}
	}
}

func (b rexEventBody) event(seq uint64) rexEvent {
	event := rexEvent{seq: seq, session: b.Payload.SessionID}
	switch b.Type {
	case "event_dropped":
		event.kind = rexDropped
	case "session_destroyed":
		event.kind = rexSessionDestroyed
	case "session_created", "session_moved", "session_label_changed":
		event.kind = rexSessionsChanged
	case "session_event":
		b.sessionEvent(&event)
	}
	return event
}

func (b rexEventBody) sessionEvent(event *rexEvent) {
	change := b.Payload.Event
	p := change.Payload
	switch change.Type {
	case "session_view_changed":
		event.kind, event.revision = rexViewChanged, p.Revision
	case "block_event":
		if p.Creator != "com.superlogical.terminal" {
			return
		}
		switch p.Name {
		case "process_changed", "child_exited":
			event.change = rexBlockChanged
		case "program_status_changed", "program_status_removed":
			event.change = rexStatusChanged
		default:
			return
		}
		event.kind, event.block = rexTerminalChanged, p.BlockID
	}
}

// The receiver tracks every event number. Only events that can change the
// observation consume queue space.
type rexEventSequence struct {
	active, seen          bool
	first, last, previous uint64
	early                 []rexEvent
}

func (s *rexEventSequence) observe(event rexEvent) (bool, error) {
	if s.active {
		if event.seq != s.last+1 {
			return false, sequenceError(s.last+1, event.seq)
		}
		s.last = event.seq
		return event.kind != rexIgnored, nil
	}
	// Only the contiguous suffix after the attach reply's floor matters.
	// Retain its start and the highest number preceding that suffix.
	if !s.seen || event.seq != s.last+1 {
		s.first, s.previous = event.seq, max(s.previous, s.last)
	}
	s.seen, s.last = true, event.seq
	if event.kind != rexIgnored {
		if len(s.early) == rexPendingLimit {
			return false, errors.New("Rex subscription overflow")
		}
		s.early = append(s.early, event)
	}
	return false, nil
}

func (s *rexEventSequence) attach(floor uint64) ([]rexEvent, error) {
	if s.previous > floor {
		return nil, sequenceError(floor+1, s.previous)
	}
	if s.last > floor && s.first > floor+1 {
		return nil, sequenceError(floor+1, s.first)
	}
	s.active, s.last = true, max(floor, s.last)
	early := slices.DeleteFunc(s.early, func(event rexEvent) bool { return event.seq <= floor })
	s.early = nil
	return early, nil
}

func sequenceError(expected, received uint64) error {
	return fmt.Errorf("Rex event sequence: expected %d, received %d", expected, received)
}
