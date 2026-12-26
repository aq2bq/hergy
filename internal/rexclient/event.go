package rexclient

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// EventKind identifies the Rex resource affected by an event.
type EventKind uint8

// Event kinds used to update observations of Rex.
const (
	rexIgnored EventKind = iota
	EventDropped
	SessionDestroyed
	SessionsChanged
	ViewChanged
	TerminalChanged
)

// Event carries the change reported by a Rex control event.
type Event struct {
	Kind     EventKind   `json:"Kind"`
	Seq      uint64      `json:"Seq"`
	Session  string      `json:"Session"`
	Block    string      `json:"Block"`
	Revision uint64      `json:"Revision"`
	Change   BlockChange `json:"Change"`
}

type rexEventEnvelope struct {
	Type    string          `json:"Type"`
	Payload json.RawMessage `json:"Payload"`
}

func decodeRexEvent(seq uint64, payload json.RawMessage) (Event, error) {
	var envelope rexEventEnvelope
	if err := json.Unmarshal(payload, &envelope); err != nil {
		return Event{}, err
	}
	event := Event{Seq: seq}
	switch envelope.Type {
	case "event_dropped":
		event.Kind = EventDropped
	case "session_destroyed":
		event.Kind = SessionDestroyed
	case "session_created", "session_moved", "session_label_changed":
		event.Kind = SessionsChanged
	case "session_event":
		err := decodeRexSessionEvent(&event, envelope.Payload)
		return event, err
	default:
		return event, nil
	}
	var session struct {
		ID string `json:"session_id"`
	}
	err := decodeEventPayload(envelope.Payload, &session)
	event.Session = session.ID
	return event, err
}

func decodeRexSessionEvent(event *Event, payload json.RawMessage) error {
	var session struct {
		ID    json.RawMessage  `json:"session_id"`
		Event rexEventEnvelope `json:"Event"`
	}
	if err := decodeEventPayload(payload, &session); err != nil {
		return err
	}
	switch session.Event.Type {
	case "session_view_changed":
		var view struct {
			Revision uint64 `json:"Revision"`
		}
		if err := decodeEventPayload(session.Event.Payload, &view); err != nil {
			return err
		}
		event.Kind, event.Revision = ViewChanged, view.Revision
	case "block_event":
		if err := decodeRexBlockEvent(event, session.Event.Payload); err != nil {
			return err
		}
	}
	if event.Kind == rexIgnored {
		return nil
	}
	return decodeEventPayload(session.ID, &event.Session)
}

func decodeRexBlockEvent(event *Event, payload json.RawMessage) error {
	var block struct {
		ID      json.RawMessage `json:"block_id"`
		Creator string          `json:"creator_name"`
		Name    string          `json:"Name"`
	}
	if err := decodeEventPayload(payload, &block); err != nil {
		return err
	}
	if block.Creator != "com.superlogical.terminal" {
		return nil
	}
	switch block.Name {
	case "process_changed", "child_exited":
		event.Change = BlockChanged
	case "program_status_changed", "program_status_removed":
		event.Change = StatusChanged
	default:
		return nil
	}
	event.Kind = TerminalChanged
	return decodeEventPayload(block.ID, &event.Block)
}

func decodeEventPayload(payload json.RawMessage, dst any) error {
	if len(payload) == 0 {
		return nil
	}
	return json.Unmarshal(payload, dst)
}

// The receiver tracks every event number. Only events that can change the
// observation consume queue space.
type rexEventSequence struct {
	active, seen          bool
	first, last, previous uint64
	early                 []Event
}

func (s *rexEventSequence) observe(event Event) (bool, error) {
	if s.active {
		if event.Seq != s.last+1 {
			return false, sequenceError(s.last+1, event.Seq)
		}
		s.last = event.Seq
		return event.Kind != rexIgnored, nil
	}
	// Only the contiguous suffix after the attach reply's floor matters.
	// Retain its start and the highest number preceding that suffix.
	if !s.seen || event.Seq != s.last+1 {
		s.first, s.previous = event.Seq, max(s.previous, s.last)
	}
	s.seen, s.last = true, event.Seq
	if event.Kind != rexIgnored {
		if len(s.early) == pendingLimit {
			return false, errors.New("Rex subscription overflow") //nolint:staticcheck // ST1005: preserve Rex as a proper name in the diagnostic.
		}
		s.early = append(s.early, event)
	}
	return false, nil
}

func (s *rexEventSequence) attach(floor uint64) ([]Event, error) {
	if s.previous > floor {
		return nil, sequenceError(floor+1, s.previous)
	}
	if s.last > floor && s.first > floor+1 {
		return nil, sequenceError(floor+1, s.first)
	}
	s.active, s.last = true, max(floor, s.last)
	early := slices.DeleteFunc(s.early, func(event Event) bool { return event.Seq <= floor })
	s.early = nil
	return early, nil
}

func sequenceError(expected, received uint64) error {
	return fmt.Errorf("Rex event sequence: expected %d, received %d", expected, received) //nolint:staticcheck // ST1005: preserve Rex as a proper name in the diagnostic.
}

// BlockChange identifies the native facts invalidated by a terminal event.
type BlockChange uint8

// Change flags for the process and its status records.
const (
	StatusChanged BlockChange = 1 << iota
	ProcessChanged
	BlockChanged = ProcessChanged | StatusChanged
)

const pendingLimit = 64
