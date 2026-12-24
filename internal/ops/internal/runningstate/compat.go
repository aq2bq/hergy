// Package runningstate preserves the operations API while callers move to
// Staffing's statefile adapter.
package runningstate

import (
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/statefile"
)

// State is an immutable reading of a Staffing registration.
type State = statefile.Reading

// Generation identifies the saved launch.
type Generation = statefile.Generation

// Launch carries the startup inputs.
type Launch = statefile.LaunchInputs

// Workspace is the protocol session chosen for the launch.
type Workspace = statefile.Workspace

// WorkerDefinition is the launch's saved worker profile.
type WorkerDefinition = statefile.WorkerDefinition

// Doc is the saved text of a rule document.
type Doc = statefile.Doc

// Receipt is a saved confirmed prompt.
type Receipt = statefile.Receipt

// Worker is a saved hire row.
type Worker = statefile.Worker

// RexAttempt is the saved invocation projection.
type RexAttempt = statefile.RexAttempt

// Topology is the saved locally edited definition.
type Topology = statefile.Topology

// Registrations caches immutable readings of unchanged registrations.
type Registrations = statefile.Registrations

// Store provides the Staffing statefile and its transitional Recovery wiring.
type Store struct{ statefile.Store }

// ErrReserved means the team name is reserved by another launch.
var ErrReserved = statefile.ErrReserved

// ErrRunChanged means an operation's launch has been superseded.
var ErrRunChanged = statefile.ErrRunChanged

// ErrTopologyChanged means an edit no longer applies to the active launch.
var ErrTopologyChanged = statefile.ErrTopologyChanged

// Open selects the machine's state directory.
func Open() (Store, error) {
	store, err := statefile.Open()
	return Store{store}, err
}

// At selects the state directory.
func At(dir string) Store { return Store{statefile.At(dir)} }

// StartFingerprint computes the persisted fingerprint for one startup command.
func StartFingerprint(kind string, args []string) string {
	return statefile.StartFingerprint(kind, args)
}

// EnvFingerprint computes the persisted fingerprint for a startup environment.
func EnvFingerprint(env map[string]string) string { return statefile.EnvFingerprint(env) }

// ReplaceRecoveryAttempt starts the replacement if Recovery approves the
// matching registration under the Staffing lock.
func (s Store) ReplaceRecoveryAttempt(team name.TeamName, gen Generation, previous RexAttempt, kind agentkind.Kind,
	approve func(staffing.Agent, staffing.ReplacementRequest) recovery.ReplacementApproval) (RexAttempt, error) {
	if approve == nil {
		return RexAttempt{}, ErrRunChanged
	}
	return s.ReplaceAttempt(team, gen, previous, kind, func(l *staffing.Launch, current staffing.Agent, request staffing.ReplacementRequest, id staffing.InvocationID, kind agentkind.Kind) error {
		_, err := approve(current, request).Begin(l, id, kind)
		return err
	})
}
