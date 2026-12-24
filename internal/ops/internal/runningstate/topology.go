package runningstate

import (
	"errors"
	"slices"

	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/statefile"
)

// Topology holds the common ancestor and the figure edited in this run.
// Neither document is ever written back to the definition.
type Topology = statefile.Topology

// Topology returns a detached reading. The zero value follows the definition.
func (s State) Topology() Topology {
	if s.model == nil {
		return Topology{}
	}
	current := s.model.Registration().Topology
	if current == nil {
		return Topology{}
	}
	return Topology(*current)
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
		text, err := (source.Disk{}).Read(source.Doc{Path: state.Launch().TeamYAML.String()})
		if err != nil {
			return err
		}
		// Validation included the names of already hired workers.
		if state.TopologyHash(text) != hash || !slices.Equal(state.Workers(), before.Workers()) {
			return ErrTopologyChanged
		}
		state.model.SetTopology(nil)
		if edited != text {
			state.model.SetTopology(&staffing.Topology{Base: text, Edited: edited})
		}
		if err := s.writeLaunch(name, state.model); err != nil {
			return err
		}
		saved = state
		return nil
	})
	return saved, err
}
