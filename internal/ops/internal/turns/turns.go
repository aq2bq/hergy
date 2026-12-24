// Package turns adapts the watcher notes, files, and terminal actions.
package turns

import (
	"github.com/aq2bq/hergy/internal/turntaking"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

// Human is the outside of the loop: the person today, a parent team one day
// (d-b024). It is who holds the turn when no member does, who opens a turn that
// no member opened, and where a turn goes when hergy cannot tell where else.
const Human = "human"

// Nobody is a member's answer that its result is for no one: the loop rests,
// and the outside is told.
const Nobody = "nobody"

// State is the legacy file view used by hergy status and the turn screen.
// Turn-taking owns the live model and projects this view for those readers.
type State = turnfile.LegacyState

// Opening is one party opening a member's turn: who, and when.
type Opening = turnfile.LegacyOpening

// Question is what hergy sent a member whose turn ended unhanded.
type Question = turnfile.LegacyQuestion

// Rest is one turn that ended as the outside's while later openings waited.
type Rest = turnfile.LegacyRest

// OpenGrace is how long a member that rested stays stopped before a tell that
// came during that turn is taken as answered in it: a harness that starts a
// new turn for a queued message does so within a second or two; one that
// folded it into the running turn starts nothing.
const OpenGrace = turntaking.OpenGrace

// Stop is one stop as Rex reported it: its seq and when the watcher saw it.
type Stop = turnfile.LegacyStop

// Handoff is one member's hergy tell as the state keeps it: when, and to whom
// (a short name, or Human).
type Handoff = turnfile.LegacyTell

// IsHuman reports whether a command names the outside.
func IsHuman(name string) bool { return turntaking.NamesOutside(name) }
