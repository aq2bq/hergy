package runningstate

import (
	"crypto/rand"
	"errors"
	"fmt"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
)

// RexAttempt is an invocation staged before Rex starts its process.
type RexAttempt struct {
	ID          string         `json:"id"`
	Label       string         `json:"label"`
	Kind        agentkind.Kind `json:"kind"`
	BlockID     string         `json:"block_id,omitempty"`
	WindowID    string         `json:"window_id,omitempty"`
	SeenBlockID string         `json:"seen_block_id,omitempty"`
	SessionID   string         `json:"session_id,omitempty"`
}

// RexAttempt reads the current invocation for the given block label.
func (s State) RexAttempt(label string) (RexAttempt, bool) {
	attempt, ok := s.data.RexAttempts[label]
	return attempt, ok
}

// RexAttempts returns the run’s placements and pending invocations.
func (s State) RexAttempts() []RexAttempt {
	attempts := make([]RexAttempt, 0, len(s.data.RexAttempts))
	for _, attempt := range s.data.RexAttempts {
		attempts = append(attempts, attempt)
	}
	return attempts
}

// ErrRunChanged reports a replaced generation or invocation.
var ErrRunChanged = errors.New("team run changed")

// NewRexAttempt records an invocation before creating the block.
func (s Store) NewRexAttempt(team name.InstanceName, gen Generation, label string, kind agentkind.Kind) (RexAttempt, error) {
	return s.reserveRexAttempt(team, gen, label, kind, "")
}

// ReplaceRexAttempt accepts only the previously placed invocation.
func (s Store) ReplaceRexAttempt(team name.InstanceName, gen Generation, previous RexAttempt, kind agentkind.Kind) (RexAttempt, error) {
	if previous.ID == "" || previous.BlockID == "" {
		return RexAttempt{}, ErrRunChanged
	}
	return s.reserveRexAttempt(team, gen, previous.Label, kind, previous.ID)
}

func (s Store) reserveRexAttempt(team name.InstanceName, gen Generation, label string, kind agentkind.Kind, previous string) (RexAttempt, error) {
	a := RexAttempt{ID: rand.Text(), Label: label, Kind: kind}
	err := s.mutateRex(team, gen, func(data *snapshot) error {
		if data.RexAttempts[label].ID != previous {
			return ErrRunChanged
		}
		if data.RexAttempts == nil {
			data.RexAttempts = make(map[string]RexAttempt)
		}
		data.RexAttempts[label] = a
		return nil
	})
	return a, err
}

// CancelRexAttempt drops a failed creation while preserving a later attempt.
func (s Store) CancelRexAttempt(team name.InstanceName, gen Generation, a, previous RexAttempt) error {
	return s.mutateRex(team, gen, func(data *snapshot) error {
		current := data.RexAttempts[a.Label]
		if current.ID != a.ID || current.BlockID != "" {
			return ErrRunChanged
		}
		if previous.ID == "" {
			delete(data.RexAttempts, a.Label)
		} else {
			data.RexAttempts[a.Label] = previous
		}
		return nil
	})
}

// RestoreRexAttempt restores an invocation after its failed replacement was closed.
func (s Store) RestoreRexAttempt(team name.InstanceName, gen Generation, replacement, previous RexAttempt) error {
	return s.mutateRex(team, gen, func(data *snapshot) error {
		current := data.RexAttempts[replacement.Label]
		if current.ID != replacement.ID || current.BlockID != replacement.BlockID {
			return ErrRunChanged
		}
		data.RexAttempts[previous.Label] = previous
		return nil
	})
}

// PlaceRexAttempt attaches the returned block to its invocation.
func (s Store) PlaceRexAttempt(team name.InstanceName, gen Generation, a RexAttempt, window rexid.Window, block rexid.Block) error {
	return s.mutateRex(team, gen, func(data *snapshot) error {
		current := data.RexAttempts[a.Label]
		if current.ID != a.ID {
			return ErrRunChanged
		}
		current.WindowID, current.BlockID = window.String(), block.String()
		if current.SeenBlockID != "" && current.SeenBlockID != current.BlockID {
			current.SeenBlockID, current.SessionID = "", ""
		}
		if current.SessionID == "" {
			current.SessionID = a.SessionID
		}
		data.RexAttempts[a.Label] = current
		return nil
	})
}

// ObserveRexTurn binds a native session to a reported block, even when the
// block creation request has yet to return its ID.
func (s Store) ObserveRexTurn(team name.InstanceName, generation, label, attempt, source string, block rexid.Block, sessionID string) (bool, error) {
	changed := false
	err := s.mutateRex(team, Generation{value: generation}, func(data *snapshot) error {
		a := data.RexAttempts[label]
		if a.ID == "" || a.ID != attempt || a.Kind.String() != source || (a.BlockID != "" && a.BlockID != block.String()) {
			return ErrRunChanged
		}
		if sessionID != "" {
			changed = a.SessionID != sessionID || a.SeenBlockID != block.String()
			a.SeenBlockID, a.SessionID = block.String(), sessionID
			data.RexAttempts[label] = a
		}
		return nil
	})
	return changed && err == nil, err
}

func (s Store) mutateRex(team name.InstanceName, gen Generation, change func(*snapshot) error) error {
	applied := false
	err := s.WithGeneration(team, gen, func(state State) error {
		if err := change(&state.data); err != nil {
			return err
		}
		applied = true
		return s.write(team, state.data)
	})
	if err == nil && !applied {
		return ErrRunChanged
	}
	return err
}

func validateRexAttempts(data snapshot) error {
	for label, a := range data.RexAttempts {
		if a.Label != label || a.ID == "" || (a.WindowID == "") != (a.BlockID == "") {
			return fmt.Errorf("invalid Rex placement for %q", label)
		}
		if a.WindowID != "" {
			if _, err := rexid.ParseWindow(a.WindowID); err != nil {
				return err
			}
		}
		for _, raw := range []string{a.BlockID, a.SeenBlockID} {
			if raw != "" {
				if _, err := rexid.ParseBlock(raw); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
