package ops

import (
	"context"
	"maps"
	"slices"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	target "github.com/aq2bq/hergy/internal/selection"
	"github.com/aq2bq/hergy/internal/staffing"
)

// downWorker is one worker hergy down closes on its own: the team it belongs to,
// the short name on its tab ("worker:<team>/<short>"), its agent name, and the
// tab's label.
type downWorker struct {
	Team  domainname.Seen
	Short domainname.Seen
	Agent domainname.Seen
	Label domainname.Seen
	Plan  staffing.Down
}

// runningWorkersOf is every worker of the running teams, read from the tabs hergy
// made for them ("worker:<team>/<worker>"). A tab whose team is not running is
// not one: only a running team's workers can be closed by name (d-fa05).
func runningWorkersOf(tabs []staffingrex.TeamTab, running []staffingrex.Running) []downWorker {
	live := make(map[string]bool, len(running))
	for _, one := range running {
		live[one.Team.String()] = true
	}
	registered := make(map[domainname.Seen]bool)
	var out []downWorker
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
				out = append(out, downWorker{Team: name, Agent: short.Agent(), Short: short.Short(), Label: label, Plan: plan})
				registered[short.Agent()] = true
			}
		}
	}
	for _, tab := range tabs {
		worker, ok := tab.Label.WorkerTab()
		if !ok || !live[worker.Team().String()] || registered[worker.Agent()] {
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
func pickDown(running []staffingrex.Running, tabs []staffingrex.TeamTab, input target.Input) (staffingrex.Running, *downWorker, error) {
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
		return staffingrex.Running{}, nil, err
	}
	switch chosen := choice.(type) {
	case target.DownTeam:
		one, _ := staffingrex.FindRunning(running, chosen.Team.String())
		return one, nil, nil
	case target.DownWorker:
		worker := chosen.Worker
		for _, candidate := range owned {
			if candidate.Team == worker.Team && candidate.Agent == worker.Agent {
				return staffingrex.Running{}, &candidate, nil
			}
		}
		panic("unreachable worker choice")
	default:
		panic("unreachable down choice")
	}
}

// DownTarget is the resolved team or worker. Only the resolver can construct
// one, so execution cannot replace its observed identity with an unchecked name.
type DownTarget struct {
	team    staffingrex.Running
	worker  *downWorker
	tabs    []staffingrex.TeamTab
	stopped bool
}

// IsWorker reports which of the two stop operations accepts this target.
func (s DownTarget) IsWorker() bool { return s.worker != nil }

// ResolveDown resolves the CLI word against one reading of Rex, including a
// tab left by a start that stopped before a member ran.
func ResolveDown(input target.Input) (DownTarget, error) {
	ctx := context.Background()
	reader, err := openRex(ctx)
	if err != nil {
		return DownTarget{}, err
	}
	defer reader.Close()
	read := observeSession(ctx, reader, input.String())
	if read.Err != nil {
		return DownTarget{}, read.Err
	}
	if target, found, err := registeredTeamDown(read, input.String()); found {
		return target, err
	}
	if _, explicit := domainname.ParseTeamName(input.String()); explicit == nil {
		read = observeSession(ctx, reader, "")
		if read.Err != nil {
			return DownTarget{}, read.Err
		}
	}
	running := downRuns(read)
	var tabs []staffingrex.TeamTab
	for _, one := range running {
		tabs = append(tabs, read.forRun(one.State).Tabs...)
	}
	chosen, worker, err := pickDown(running, tabs, input)
	if err == nil {
		if worker != nil {
			owner, _ := staffingrex.FindRunning(running, worker.Team.String())
			return DownTarget{team: owner, worker: worker, tabs: tabs}, nil
		}
		return teamDownTarget(chosen, tabs), nil
	}
	return DownTarget{}, err
}

// downRuns includes registrations whose tab is absent from the observation.
func downRuns(read session) []staffingrex.Running {
	runs := slices.Clone(read.Runs)
	for _, name := range slices.Sorted(maps.Keys(read.ByTeam)) {
		if _, ok := staffingrex.FindRunning(runs, name); ok {
			continue
		}
		inventory := read.ByTeam[name]
		if inventory.Err != nil || inventory.state.Generation().String() == "" {
			continue
		}
		launch := inventory.state.Launch()
		runs = append(runs, staffingrex.Running{State: inventory.state, Team: inventory.state.Name().Ref(),
			Definition: launch.Definition.String(), Project: launch.Project})
	}
	return runs
}

// registeredTeamDown resolves a named run even when it has no Rex window.
func registeredTeamDown(read session, name string) (DownTarget, bool, error) {
	inventory, found := read.ByTeam[name]
	if !found || inventory.Err != nil {
		return DownTarget{}, found, inventory.Err
	}
	state := inventory.state
	launch := state.Launch()
	one := staffingrex.Running{State: state, Team: state.Name().Ref(), Definition: launch.Definition.String(), Project: launch.Project}
	return teamDownTarget(one, inventory.Tabs), true, nil
}

// teamDownTarget chooses the stopped-pane route when no member agent remains.
func teamDownTarget(one staffingrex.Running, tabs []staffingrex.TeamTab) DownTarget {
	return DownTarget{team: one, tabs: tabs, stopped: !hasLiveAgent(tabs, one.Team.Observation()) && len(staffingrex.MemberPanes(tabs, one.Team.Observation())) > 0}
}

func hasLiveAgent(tabs []staffingrex.TeamTab, name domainname.Seen) bool {
	return len(staffingrex.MemberAgents(tabs, name)) > 0
}
