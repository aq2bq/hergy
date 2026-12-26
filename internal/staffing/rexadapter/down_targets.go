package rexadapter

import (
	"errors"
	"slices"
	"strings"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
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
	var workers []staffing.DownWorkerName
	owned := runningWorkersOf(running)
	for _, worker := range owned {
		workers = append(workers, staffing.DownWorkerName{Team: worker.Team, Short: worker.Short, Agent: worker.Agent, Label: worker.Label})
	}
	choice := staffing.DownRequest(input.String()).Select(teams, workers)
	if err := DownSelectionError(input.String(), teams, choice); err != nil {
		return Running{}, nil, err
	}
	if len(choice.Workers) != 0 {
		worker := choice.Workers[0]
		for _, candidate := range owned {
			if candidate.Team == worker.Team && candidate.Agent == worker.Agent {
				return Running{}, &candidate, nil
			}
		}
		panic("unreachable worker choice")
	}
	one, _ := FindRunning(running, choice.Team.String())
	return one, nil, nil
}

// DownSelectionError renders a rejection from Staffing's name resolution.
func DownSelectionError(raw string, teams []domainname.Seen, selection staffing.DownSelection) error {
	switch selection.Refusal {
	case staffing.DownNoTeam:
		return i18n.Errorf("error.no_running_teams")
	case staffing.DownNeedTeam:
		names := make([]string, len(teams))
		for i, team := range teams {
			names[i] = team.String()
		}
		return errors.New(i18n.Tf("error.need_running_team", strings.Join(names, i18n.T("list.separator"))) + "\n" + i18n.Tf("next", "status"))
	case staffing.DownBoth:
		return i18n.Errorf("error.down_both", raw, selection.Team, selection.Workers[0].Agent)
	case staffing.DownAmbiguousWorker:
		names := make([]string, len(selection.Workers))
		for i, worker := range selection.Workers {
			names[i] = worker.Agent.String()
		}
		return i18n.Errorf("error.worker_ambiguous", raw, strings.Join(names, i18n.T("list.separator")))
	case staffing.DownNotFound:
		return errors.New(i18n.Tf("error.down_not_found", raw) + "\n" + i18n.Tf("next", "status"))
	case staffing.DownNoRefusal:
	}
	return nil
}

// IncludeRegisteredRuns includes known launches whose tabs were not observed.
func IncludeRegisteredRuns(running []Running, registrations []staffingfile.Reading) []Running {
	names := make([]domainname.Seen, len(running))
	for i, run := range running {
		names[i] = run.Team.Observation()
	}
	launches := make([]*staffing.Launch, len(registrations))
	for i, registration := range registrations {
		launches[i] = registration.Staffing()
	}
	runs := slices.Clone(running)
	for _, i := range staffing.RegisteredDownCandidates(names, launches) {
		runs = append(runs, RegisteredRun(registrations[i]))
	}
	return runs
}

// RegisteredRun projects the launch facts used to close a team without its tab.
func RegisteredRun(state staffingfile.Reading) Running {
	launch := state.Launch()
	return Running{State: state, Team: state.Name().Ref(), Template: launch.Template.String(), Project: launch.Project}
}

// ObserveInstanceDown supplies named member panes and live agents for the plan.
func ObserveInstanceDown(tabs []InstanceTab, team domainname.Seen) staffing.InstanceDownState {
	return staffing.InstanceDownState{Members: MemberPanes(tabs, team), LiveMembers: MemberAgents(tabs, team)}
}
