// Package runningstate is the storage and inspection adapter for Staffing's
// launch registration. Historical launch records have their own store.
package runningstate

import (
	"os"
	"slices"
	"time"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/statefile"
)

// State is an immutable reading. Its slices are never shared with callers.
type State struct {
	model  *staffing.Launch
	file   os.FileInfo
	launch Launch
}

// Generation identifies one Begin. Only the state boundary can construct it.
type Generation struct{ value string }

func (g Generation) String() string { return g.value }

// Generation is the run this reading belongs to, including a run with no receipts.
func (s State) Generation() Generation {
	if s.model == nil {
		return Generation{}
	}
	return Generation{value: string(s.model.Ref())}
}

// Launch supplies the facts fixed when a team's tab is about to be created.
type Launch struct {
	Definition       domainname.DefinitionName
	Project          domainplace.Project
	Layer            domainplace.Selection
	TeamYAML         domainplace.Project
	Workspace        Workspace
	StartedAt        time.Time
	Executable, Lang string
	Workers          []WorkerDefinition
}

// Workspace is the saved Rex session chosen for a launch.
type Workspace = statefile.Workspace

// WorkerDefinition records the original worker slot and its profile fingerprints.
type WorkerDefinition = statefile.WorkerDefinition

// Doc is the rule text included in a confirmed prompt.
type Doc = statefile.Doc

// Receipt is the original on-disk view of a confirmed prompt.
type Receipt = statefile.Receipt

// Worker is the on-disk view of an individual hire.
type Worker = statefile.Worker
type snapshot = statefile.LegacyRegistration

// SameReading reports whether two values came from the same registration version.
func (s State) SameReading(other State) bool { return source.SameVersion(s.file, other.file) }

// Name is the checked team name identifying this run.
func (s State) Name() domainname.TeamName {
	if s.model == nil {
		return domainname.TeamName{}
	}
	name, _ := domainname.ParseTeamName(s.model.Team())
	return name
}

// Launch returns the immutable startup facts and a detached worker definition.
func (s State) Launch() Launch {
	launch := s.launch
	launch.Workers = slices.Clone(launch.Workers)
	return launch
}

// Members returns detached copies of the latest confirmed receipts.
func (s State) Members() []Receipt {
	if s.model == nil {
		return nil
	}
	received := s.model.Registration().Received
	if len(received) == 0 {
		return nil
	}
	out := make([]Receipt, 0, len(received))
	for _, r := range received {
		out = append(out, statefile.FromReceipt(r))
	}
	return out
}

// Workers returns the workers still belonging to this run.
func (s State) Workers() []Worker {
	if s.model == nil {
		return nil
	}
	hires := s.model.Registration().Hires
	if len(hires) == 0 {
		return nil
	}
	out := make([]Worker, 0, len(hires))
	for _, h := range hires {
		out = append(out, Worker(h))
	}
	return out
}

// Staffing returns a detached model of this reading.
func (s State) Staffing() *staffing.Launch {
	if s.model == nil {
		return nil
	}
	return staffing.Restore(s.model.Registration())
}

// AcceptTurnDone routes a hook signal through the registered invocation.
func (s State) AcceptTurnDone(signal staffing.TurnDoneSignal) (staffing.AcceptedTurnDone, staffing.SignalDisposition) {
	return s.model.AcceptTurnDone(signal)
}

// ResolveTellOrigin attributes an observed caller without consulting turn state.
func (s State) ResolveTellOrigin(pane staffing.PaneRef, observed []staffing.PaneObservation) (staffing.AcceptedTellOrigin, bool) {
	return s.model.ResolveTellOrigin(pane, observed)
}

// PlanWorkerDown identifies the saved hire and all its owned panes.
func (s State) PlanWorkerDown(label string) (staffing.Down, bool) {
	if s.model == nil {
		return staffing.Down{}, false
	}
	return s.model.PlanWorkerDown(label)
}

// OwnsWorkerDown checks whether the same hire and pane set are still registered.
func (s State) OwnsWorkerDown(plan staffing.Down) bool {
	return s.model != nil && s.model.OwnsWorkerDown(plan)
}
