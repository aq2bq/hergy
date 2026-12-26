package app

import (
	"context"
	"maps"
	"slices"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	target "github.com/aq2bq/hergy/internal/selection"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

// DownTarget is the resolved team instance or worker. Only the resolver can construct
// one, so execution cannot replace its observed identity with an unchecked name.
type DownTarget struct {
	team     staffingrex.Running
	worker   *staffingrex.DownWorker
	tabs     []staffingrex.InstanceTab
	observed staffing.InstanceDownState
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
	_, found := read.ByInstance[input.String()]
	switch staffing.DownRequest(input.String()).AfterRegistrationRead(found) {
	case staffing.DownUseRegistration:
		target, _, err := registeredInstanceDown(read, input.String())
		return target, err
	case staffing.DownReadAll:
		read = observeSession(ctx, reader, "")
		if read.Err != nil {
			return DownTarget{}, read.Err
		}
	case staffing.DownUseCandidates:
	}
	running := downRuns(read)
	var tabs []staffingrex.InstanceTab
	for _, one := range running {
		tabs = append(tabs, read.forRun(one.State).Tabs...)
	}
	chosen, worker, err := staffingrex.PickDown(running, input)
	if err == nil {
		if worker != nil {
			owner, _ := staffingrex.FindRunning(running, worker.Instance.String())
			return DownTarget{team: owner, worker: worker, tabs: tabs}, nil
		}
		return teamDownTarget(chosen, tabs), nil
	}
	return DownTarget{}, err
}

// downRuns includes registrations whose tab is absent from the observation.
func downRuns(read session) []staffingrex.Running {
	var registrations []staffingfile.Reading
	for _, name := range slices.Sorted(maps.Keys(read.ByInstance)) {
		inventory := read.ByInstance[name]
		if inventory.Err == nil {
			registrations = append(registrations, inventory.state)
		}
	}
	return staffingrex.IncludeRegisteredRuns(read.Runs, registrations)
}

// registeredInstanceDown resolves a named run even when it has no Rex window.
func registeredInstanceDown(read session, name string) (DownTarget, bool, error) {
	inventory, found := read.ByInstance[name]
	if !found || inventory.Err != nil {
		return DownTarget{}, found, inventory.Err
	}
	return teamDownTarget(staffingrex.RegisteredRun(inventory.state), inventory.Tabs), true, nil
}

// teamDownTarget assembles the close target from one team instance's observation.
func teamDownTarget(one staffingrex.Running, tabs []staffingrex.InstanceTab) DownTarget {
	return DownTarget{team: one, tabs: tabs, observed: staffingrex.ObserveInstanceDown(tabs, one.Instance.Observation())}
}
