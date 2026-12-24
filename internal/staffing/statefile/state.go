package statefile

import (
	"os"
	"time"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing"
)

// Reading is an immutable reading. Its slices are never shared with callers.
type Reading struct {
	model    *staffing.Launch
	file     os.FileInfo
	location launchLocation
}

// Generation is the run this reading belongs to, including a run with no receipts.
func (s Reading) Generation() staffing.LaunchRef {
	if s.model == nil {
		return ""
	}
	return s.model.Ref()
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
	return s.model.Name()
}

// Launch returns the immutable startup facts and a detached worker definition.
func (s Reading) Launch() LaunchInputs {
	if s.model == nil {
		return LaunchInputs{}
	}
	location := s.model.Location()
	return LaunchInputs{Definition: s.location.definition, Project: s.location.project, Layer: domainplace.Selection(location.Layer),
		TeamYAML: s.location.teamYAML, Workspace: Workspace(location.Workspace), StartedAt: s.model.StartedAt(),
		Executable: s.model.Executable(), Lang: s.model.Language(),
		Workers: convert(s.model.WorkerProfilesAtLaunch(), func(w staffing.WorkerProfileAtLaunch) WorkerDefinition { return WorkerDefinition(w) })}
}

// Members returns detached copies of the latest confirmed receipts.
func (s Reading) Members() []Receipt {
	if s.model == nil {
		return nil
	}
	received := s.model.ReceivedPrompts()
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
	hires := s.model.Hires()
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
