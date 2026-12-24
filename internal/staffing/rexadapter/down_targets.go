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

// runningWorkersOf reads worker candidates from each launch's saved hires.
func runningWorkersOf(running []Running) []DownWorker {
	var out []DownWorker
	for _, run := range running {
		team := run.Team.Observation()
		for _, hire := range run.State.Workers() {
			agent := domainname.Observe(hire.Name)
			short := domainname.ShortIn(agent, team)
			plan, ok := run.State.PlanWorkerDown(hire.Name)
			if ok {
				label := domainname.Observe(domainname.RunningNames(run.Team).WorkerTab(short.String()))
				out = append(out, DownWorker{Team: team, Agent: agent, Short: short, Label: label, Plan: plan})
			}
		}
	}
	return out
}

// PickDown is hergy down's argument: a running team first, then, when no team
// carries the name, one worker of a running team, by its short name or its Rex
// name. A name that is both is refused, naming both, and so is a short name two
// teams' workers carry (d-fa05).
func PickDown(running []Running, input target.Input) (Running, *DownWorker, error) {
	teams := make([]domainname.Seen, len(running))
	for i, one := range running {
		teams[i] = one.Team.Observation()
	}
	var workers []target.Worker
	owned := runningWorkersOf(running)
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
