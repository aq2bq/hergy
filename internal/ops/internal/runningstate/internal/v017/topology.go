package runningstate

import (
	"errors"
	"slices"

	"github.com/aq2bq/hergy/internal/domain/document"
	"github.com/aq2bq/hergy/internal/source"
)

// Topology holds the common ancestor and the figure edited in this run.
// Neither document is ever written back to the definition.
type Topology struct {
	Base   string `json:"base"`
	Edited string `json:"edited"`
}

// Topology returns a detached reading. The zero value follows the definition.
func (s State) Topology() Topology {
	if s.data.Topology == nil {
		return Topology{}
	}
	return *s.data.Topology
}

// TopologyHash binds edits to one launch, its current source and its edits,
// independent of changes to workers and member receipts.
func (s State) TopologyHash(current string) string {
	t := s.Topology()
	return source.Hash(s.Generation().String() + "\x00" + source.Hash(current) + "\x00" + source.Hash(t.Base) + "\x00" + source.Hash(t.Edited))
}

// ErrTopologyChanged means that an editor no longer holds the current run.
var ErrTopologyChanged = errors.New("team topology changed")

// SaveTopology compares the base and the run again inside the state lock.
// An obsolete editor must never replace a new launch or resurrect a closed one.
func (s Store) SaveTopology(before State, hash, edited string) (State, error) {
	name := before.Name()
	var saved State
	err := s.locked(name, func() error {
		state, exists, err := s.Read(name)
		if err != nil {
			return err
		}
		if !exists || state.Generation() != before.Generation() {
			return ErrTopologyChanged
		}
		text, err := (source.Disk{}).Read(document.Doc{Path: state.Launch().TeamYAML.String()})
		if err != nil {
			return err
		}
		// Validation included the names of already hired workers.
		if state.TopologyHash(text) != hash || !slices.Equal(state.data.Workers, before.data.Workers) {
			return ErrTopologyChanged
		}
		state.data.Topology = nil
		if edited != text {
			state.data.Topology = &Topology{Base: text, Edited: edited}
		}
		if err := s.write(name, state.data); err != nil {
			return err
		}
		saved = state
		return nil
	})
	return saved, err
}
