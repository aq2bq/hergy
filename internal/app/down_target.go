package app

import (
	"context"
	"maps"
	"slices"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	target "github.com/aq2bq/hergy/internal/selection"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

// DownTarget is the resolved team or worker. Only the resolver can construct
// one, so execution cannot replace its observed identity with an unchecked name.
type DownTarget struct {
	team    staffingrex.Running
	worker  *staffingrex.DownWorker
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
	chosen, worker, err := staffingrex.PickDown(running, tabs, input)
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
	var registrations []staffingfile.Reading
	for _, name := range slices.Sorted(maps.Keys(read.ByTeam)) {
		inventory := read.ByTeam[name]
		if inventory.Err == nil {
			registrations = append(registrations, inventory.state)
		}
	}
	return staffingrex.IncludeRegisteredRuns(read.Runs, registrations)
}

// registeredTeamDown resolves a named run even when it has no Rex window.
func registeredTeamDown(read session, name string) (DownTarget, bool, error) {
	inventory, found := read.ByTeam[name]
	if !found || inventory.Err != nil {
		return DownTarget{}, found, inventory.Err
	}
	return teamDownTarget(staffingrex.RegisteredRun(inventory.state), inventory.Tabs), true, nil
}

// teamDownTarget assembles the close target from one team's observation.
func teamDownTarget(one staffingrex.Running, tabs []staffingrex.TeamTab) DownTarget {
	return DownTarget{team: one, tabs: tabs, stopped: staffingrex.StoppedTeamTab(tabs, one.Team.Observation())}
}
