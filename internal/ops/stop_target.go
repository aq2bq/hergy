package ops

import (
	"context"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/ops/internal/team"
	target "github.com/aq2bq/hergy/internal/selection"
)

// downWorker is one worker hergy down closes on its own: the team it belongs to,
// the short name on its tab ("worker:<team>/<short>"), its agent name, and the
// tab's label.
type downWorker struct {
	Team  domainname.Seen
	Short domainname.Seen
	Agent domainname.Seen
	Label domainname.Seen
}

// runningWorkersOf is every worker of the running teams, read from the tabs hergy
// made for them ("worker:<team>/<worker>"). A tab whose team is not running is
// not one: only a running team's workers can be closed by name (d-fa05).
func runningWorkersOf(tabs []team.Tab, running []team.Running) []downWorker {
	live := make(map[string]bool, len(running))
	for _, one := range running {
		live[one.Team.String()] = true
	}
	var out []downWorker
	for _, tab := range tabs {
		worker, ok := tab.Label.WorkerTab()
		if !ok || !live[worker.Team().String()] {
			continue
		}
		out = append(out, downWorker{
			Team: worker.Team(), Short: worker.Short(), Agent: worker.Agent(), Label: tab.Label,
		})
	}
	return out
}

// pickDown is hergy down's argument: a running team first, then, when no team
// carries the name, one worker of a running team, by its short name or its Rex
// name. A name that is both is refused, naming both, and so is a short name two
// teams' workers carry (d-fa05).
func pickDown(running []team.Running, tabs []team.Tab, input target.Input) (team.Running, *downWorker, error) {
	teams := make([]domainname.Seen, len(running))
	for i, one := range running {
		teams[i] = one.Team.Observation()
	}
	var workers []target.Worker
	for _, worker := range runningWorkersOf(tabs, running) {
		workers = append(workers, target.Worker{Team: worker.Team, Short: worker.Short, Agent: worker.Agent, Label: worker.Label})
	}
	choice, err := input.ResolveDown(teams, workers)
	if err != nil {
		return team.Running{}, nil, err
	}
	switch chosen := choice.(type) {
	case target.DownTeam:
		one, _ := team.FindRunning(running, chosen.Team.String())
		return one, nil, nil
	case target.DownWorker:
		worker := chosen.Worker
		return team.Running{}, &downWorker{Team: worker.Team, Short: worker.Short, Agent: worker.Agent, Label: worker.Label}, nil
	default:
		panic("unreachable down choice")
	}
}

// StopTarget is the resolved team or worker. Only the resolver can construct
// one, so execution cannot replace its observed identity with an unchecked name.
type StopTarget struct {
	team    team.Running
	worker  *downWorker
	tabs    []team.Tab
	stopped bool
}

// IsWorker reports which of the two stop operations accepts this target.
func (s StopTarget) IsWorker() bool { return s.worker != nil }

// ResolveStop resolves the CLI word against one reading of Rex, including a
// tab left by a start that stopped before a member ran.
func ResolveStop(input target.Input) (StopTarget, error) {
	ctx := context.Background()
	reader, err := openRex(ctx)
	if err != nil {
		return StopTarget{}, err
	}
	defer reader.Close()
	read := observeSession(ctx, reader, input.String())
	if read.Err != nil {
		return StopTarget{}, read.Err
	}
	if target, found, err := registeredTeamStop(read, input.String()); found {
		return target, err
	}
	if _, explicit := domainname.ParseTeamName(input.String()); explicit == nil {
		read = observeSession(ctx, reader, "")
		if read.Err != nil {
			return StopTarget{}, read.Err
		}
	}
	running := read.Runs
	var tabs []team.Tab
	for _, one := range running {
		tabs = append(tabs, read.forRun(one.State).Tabs...)
	}
	chosen, worker, err := pickDown(running, tabs, input)
	if err == nil {
		if worker != nil {
			owner, _ := team.FindRunning(running, worker.Team.String())
			return StopTarget{team: owner, worker: worker, tabs: tabs}, nil
		}
		return teamStopTarget(chosen, tabs), nil
	}
	return StopTarget{}, err
}

// registeredTeamStop resolves a named run even when it has no Rex window.
func registeredTeamStop(read session, name string) (StopTarget, bool, error) {
	inventory, found := read.ByTeam[name]
	if !found || inventory.Err != nil {
		return StopTarget{}, found, inventory.Err
	}
	state := inventory.state
	launch := state.Launch()
	one := team.Running{State: state, Team: state.Name().Ref(), Definition: launch.Definition.String(), Project: launch.Project}
	return teamStopTarget(one, inventory.Tabs), true, nil
}

// teamStopTarget chooses the stopped-pane route when no member agent remains.
func teamStopTarget(one team.Running, tabs []team.Tab) StopTarget {
	return StopTarget{team: one, tabs: tabs, stopped: !hasLiveAgent(tabs, one.Team.Observation()) && len(team.MemberPanes(tabs, one.Team.Observation())) > 0}
}

func hasLiveAgent(tabs []team.Tab, name domainname.Seen) bool {
	return len(team.MemberAgents(tabs, name)) > 0
}
