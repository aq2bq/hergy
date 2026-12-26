package rexclient

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// Event carries the change reported by a Rex control event.
type Event struct {
	Seq    uint64
	Detail EventDetail
}

// EventDetail identifies the native facts affected by a Rex event.
//
//sumtype:decl
type EventDetail interface{ eventDetail() }

type (
	// EventDropped reports that Rex lost events on this subscription.
	EventDropped struct{}
	// SessionDestroyed identifies the removed Rex session.
	SessionDestroyed struct{ Session string }
	// SessionsChanged reports a change to the list of Rex sessions.
	SessionsChanged struct{}
	// ViewChanged identifies a new revision of a Rex session view.
	ViewChanged struct {
		Session  string
		Revision uint64
	}
	// TerminalChanged identifies the facts to refresh for a terminal block.
	TerminalChanged struct {
		Session, Block string
		Change         BlockChange
	}
)

func (EventDropped) eventDetail()     {}
func (SessionDestroyed) eventDetail() {}
func (SessionsChanged) eventDetail()  {}
func (ViewChanged) eventDetail()      {}
func (TerminalChanged) eventDetail()  {}

type rexEventEnvelope struct {
	Type    string          `json:"Type"`
	Payload json.RawMessage `json:"Payload"`
}

// An unrecognized event has no detail, but its sequence number still counts.
func decodeRexEvent(payload json.RawMessage) (EventDetail, error) {
	var envelope rexEventEnvelope
	if err := json.Unmarshal(payload, &envelope); err != nil {
		return nil, err
	}
	var session struct {
		ID string `json:"session_id"`
	}
	switch envelope.Type {
	case "event_dropped":
		return EventDropped{}, decodeEventPayload(envelope.Payload, &session)
	case "session_destroyed":
		err := decodeEventPayload(envelope.Payload, &session)
		return SessionDestroyed{Session: session.ID}, err
	case "session_created", "session_moved", "session_label_changed":
		return SessionsChanged{}, decodeEventPayload(envelope.Payload, &session)
	case "session_event":
		return decodeRexSessionEvent(envelope.Payload)
	}
	return nil, nil
}

func decodeRexSessionEvent(payload json.RawMessage) (EventDetail, error) {
	var session struct {
		ID    json.RawMessage  `json:"session_id"`
		Event rexEventEnvelope `json:"Event"`
	}
	if err := decodeEventPayload(payload, &session); err != nil {
		return nil, err
	}
	switch session.Event.Type {
	case "session_view_changed":
		var view struct {
			Revision uint64 `json:"Revision"`
		}
		if err := decodeEventPayload(session.Event.Payload, &view); err != nil {
			return nil, err
		}
		event := ViewChanged{Revision: view.Revision}
		err := decodeEventPayload(session.ID, &event.Session)
		return event, err
	case "block_event":
		return decodeRexBlockEvent(session.ID, session.Event.Payload)
	}
	return nil, nil
}

func decodeRexBlockEvent(sessionID, payload json.RawMessage) (EventDetail, error) {
	var block struct {
		ID      json.RawMessage `json:"block_id"`
		Creator string          `json:"creator_name"`
		Name    json.RawMessage `json:"Name"`
	}
	if err := decodeEventPayload(payload, &block); err != nil {
		return nil, err
	}
	if block.Creator != "com.superlogical.terminal" {
		return nil, nil
	}
	var name string
	if err := decodeEventPayload(block.Name, &name); err != nil {
		return nil, err
	}
	var event TerminalChanged
	switch name {
	case "process_changed", "child_exited":
		event.Change = BlockChanged
	case "program_status_changed", "program_status_removed":
		event.Change = StatusChanged
	default:
		return nil, nil
	}
	if err := decodeEventPayload(block.ID, &event.Block); err != nil {
		return nil, err
	}
	err := decodeEventPayload(sessionID, &event.Session)
	return event, err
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

func (s *rexEventSequence) observe(seq uint64, detail EventDetail) (*Event, error) {
	if s.active && seq != s.last+1 {
		return nil, sequenceError(s.last+1, seq)
	}
	if !s.active {
		// Only the contiguous suffix after the attach reply's floor matters.
		// Retain its start and the highest number preceding that suffix.
		if !s.seen || seq != s.last+1 {
			s.first, s.previous = seq, max(s.previous, s.last)
		}
		s.seen = true
	}
	s.last = seq
	if detail == nil {
		return nil, nil
	}
	event := Event{Seq: seq, Detail: detail}
	if s.active {
		return &event, nil
	}
	if len(s.early) == pendingLimit {
		return nil, errors.New("Rex subscription overflow") //nolint:staticcheck // ST1005: preserve Rex as a proper name in the diagnostic.
	}
	s.early = append(s.early, event)
	return nil, nil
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
