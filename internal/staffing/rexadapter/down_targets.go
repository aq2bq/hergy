package rexadapter

import (
	"slices"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	target "github.com/aq2bq/hergy/internal/selection"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

// DownWorker is one worker hergy down closes on its own: the team it belongs to,
// the short name on its tab ("worker:<team>/<short>"), its agent name, and the
// tab's label.
type DownWorker struct {
	Team  domainname.Seen
	Short domainname.Seen
	Agent domainname.Seen
	Label domainname.Seen
	Plan  staffing.Down
}

// runningWorkersOf is every worker of the running teams, read from the tabs hergy
// made for them ("worker:<team>/<worker>"). A tab whose team is not running is
// not one: only a running team's workers can be closed by name (d-fa05).
func runningWorkersOf(tabs []TeamTab, running []Running) []DownWorker {
	live := make(map[string]bool, len(running))
	for _, one := range running {
		live[one.Team.String()] = true
	}
	registered := make(map[domainname.Seen]bool)
	var out []DownWorker
	for _, run := range running {
		name := run.Team.Observation()
		for _, worker := range run.State.Workers() {
			label := domainname.Observe(worker.Tab)
			short, ok := label.WorkerIn(name)
			if !ok || short.Agent().String() != worker.Name {
				continue
			}
			plan, ok := run.State.PlanWorkerDown(worker.Name)
			if ok {
				out = append(out, DownWorker{Team: name, Agent: short.Agent(), Short: short.Short(), Label: label, Plan: plan})
				registered[short.Agent()] = true
			}
		}
	}
	for _, tab := range tabs {
		worker, ok := tab.Label.WorkerTab()
		if !ok || !live[worker.Team().String()] || registered[worker.Agent()] {
			continue
		}
		out = append(out, DownWorker{
			Team: worker.Team(), Short: worker.Short(), Agent: worker.Agent(), Label: tab.Label,
		})
	}
	return out
}

// PickDown is hergy down's argument: a running team first, then, when no team
// carries the name, one worker of a running team, by its short name or its Rex
// name. A name that is both is refused, naming both, and so is a short name two
// teams' workers carry (d-fa05).
func PickDown(running []Running, tabs []TeamTab, input target.Input) (Running, *DownWorker, error) {
	teams := make([]domainname.Seen, len(running))
	for i, one := range running {
		teams[i] = one.Team.Observation()
	}
	var workers []target.Worker
	owned := runningWorkersOf(tabs, running)
	for _, worker := range owned {
		workers = append(workers, target.Worker{Team: worker.Team, Short: worker.Short, Agent: worker.Agent, Label: worker.Label})
	}
	choice, err := input.ResolveDown(teams, workers)
	if err != nil {
		return Running{}, nil, err
	}
	switch chosen := choice.(type) {
	case target.DownTeam:
		one, _ := FindRunning(running, chosen.Team.String())
		return one, nil, nil
	case target.DownWorker:
		worker := chosen.Worker
		for _, candidate := range owned {
			if candidate.Team == worker.Team && candidate.Agent == worker.Agent {
				return Running{}, &candidate, nil
			}
		}
		panic("unreachable worker choice")
	default:
		panic("unreachable down choice")
	}
}

// IncludeRegisteredRuns includes known launches whose tabs were not observed.
func IncludeRegisteredRuns(running []Running, registrations []staffingfile.Reading) []Running {
	runs := slices.Clone(running)
	for _, state := range registrations {
		if _, ok := FindRunning(runs, state.Name().String()); ok || state.Generation() == "" {
			continue
		}
		runs = append(runs, RegisteredRun(state))
	}
	return runs
}

// RegisteredRun projects the launch facts used to close a team without its tab.
func RegisteredRun(state staffingfile.Reading) Running {
	launch := state.Launch()
	return Running{State: state, Team: state.Name().Ref(), Definition: launch.Definition.String(), Project: launch.Project}
}

// StoppedTeamTab has named member panes but no live member agent.
func StoppedTeamTab(tabs []TeamTab, team domainname.Seen) bool {
	return len(MemberAgents(tabs, team)) == 0 && len(MemberPanes(tabs, team)) > 0
}
