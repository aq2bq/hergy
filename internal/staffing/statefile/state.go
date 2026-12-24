package statefile

import (
	"os"
	"slices"
	"time"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing"
)

// Reading is an immutable reading. Its slices are never shared with callers.
type Reading struct {
	model  *staffing.Launch
	file   os.FileInfo
	launch LaunchInputs
}

// Generation identifies one Begin. Only the state boundary can construct it.
type Generation struct{ value string }

func (g Generation) String() string { return g.value }

// Generation is the run this reading belongs to, including a run with no receipts.
func (s Reading) Generation() Generation {
	if s.model == nil {
		return Generation{}
	}
	return Generation{value: string(s.model.Ref())}
}

// LaunchInputs supplies the facts fixed when a team's tab is about to be created.
type LaunchInputs struct {
	Definition       domainname.DefinitionName
	Project          domainplace.Project
	Layer            domainplace.Selection
	TeamYAML         domainplace.Project
	Workspace        Workspace
	StartedAt        time.Time
	Executable, Lang string
	Workers          []WorkerDefinition
}

// SameReading reports whether two values came from the same registration version.
func (s Reading) SameReading(other Reading) bool { return source.SameVersion(s.file, other.file) }

// Name is the checked team name identifying this run.
func (s Reading) Name() domainname.TeamName {
	if s.model == nil {
		return domainname.TeamName{}
	}
	name, _ := domainname.ParseTeamName(s.model.Team())
	return name
}

// Launch returns the immutable startup facts and a detached worker definition.
func (s Reading) Launch() LaunchInputs {
	launch := s.launch
	launch.Workers = slices.Clone(launch.Workers)
	return launch
}

// Members returns detached copies of the latest confirmed receipts.
func (s Reading) Members() []Receipt {
	if s.model == nil {
		return nil
	}
	received := s.model.Registration().Received
	if len(received) == 0 {
		return nil
	}
	out := make([]Receipt, 0, len(received))
	for _, r := range received {
		out = append(out, FromReceipt(r))
	}
	return out
}

// Workers returns the workers still belonging to this run.
func (s Reading) Workers() []Worker {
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
func (s Reading) Staffing() *staffing.Launch {
	if s.model == nil {
		return nil
	}
	return staffing.Restore(s.model.Registration())
}

// AcceptTurnDone routes a hook signal through the registered invocation.
func (s Reading) AcceptTurnDone(signal staffing.TurnDoneSignal) (staffing.AcceptedTurnDone, staffing.SignalDisposition) {
	return s.model.AcceptTurnDone(signal)
}

// ResolveTellOrigin attributes an observed caller without consulting turn state.
func (s Reading) ResolveTellOrigin(pane staffing.PaneRef, observed []staffing.PaneObservation) (staffing.AcceptedTellOrigin, bool) {
	return s.model.ResolveTellOrigin(pane, observed)
}

// PlanWorkerDown identifies the saved hire and all its owned panes.
func (s Reading) PlanWorkerDown(label string) (staffing.Down, bool) {
	if s.model == nil {
		return staffing.Down{}, false
	}
	return s.model.PlanWorkerDown(label)
}

// OwnsWorkerDown checks whether the same hire and pane set are still registered.
func (s Reading) OwnsWorkerDown(plan staffing.Down) bool {
	return s.model != nil && s.model.OwnsWorkerDown(plan)
}
