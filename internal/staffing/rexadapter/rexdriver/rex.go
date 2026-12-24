// Package rexdriver binds a Staffing launch to Rex sessions and panes.
package rexdriver

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/aq2bq/hergy/internal/rexclient"
	staffing "github.com/aq2bq/hergy/internal/staffing"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/rexclient/rexid"
)

// Rex knows the session and generation that own a team operation.
type Rex struct {
	ctx             context.Context
	caller          rexid.Block
	team            name.TeamName
	generation      staffing.LaunchRef
	session         rexid.Session
	store           staffingfile.Store
	run             rexCommand
	query           func(context.Context, string, any, any) error
	cleanupFailures map[staffing.PendingCleanup]bool
}

func (r *Rex) bind(team name.TeamName, gen staffing.LaunchRef, session rexid.Session, store staffingfile.Store) {
	r.team, r.generation, r.session, r.store = team, gen, session, store
}

func (r *Rex) resolveCallerSession() (string, error) {
	if r.session.String() != "" {
		return r.session.String(), nil
	}
	id, err := rexBlockSession(r.caller, r.call)
	if err != nil {
		return "", err
	}
	r.session = id
	return id.String(), nil
}

func rexBlockSession(block rexid.Block, call func(string, any, any) error) (rexid.Session, error) {
	location, found, err := resolveBlockTarget(block, "session", call)
	if err == nil && !found {
		err = ErrUnbound
	}
	return location.Session, err
}

// LocatePane resolves a registered block ID across the entire Rex server.
// It reports absence only when Rex returns not_found for the full ID.
func (r *Rex) LocatePane(pane staffing.PaneRef) (staffingrex.PaneLocation, bool, error) {
	return locatePane(pane, r.call)
}

func locatePane(pane staffing.PaneRef, call func(string, any, any) error) (staffingrex.PaneLocation, bool, error) {
	block, err := rexid.ParseBlock(string(pane))
	if err != nil {
		return staffingrex.PaneLocation{}, false, err
	}
	return resolveBlockTarget(block, "block", call)
}

// LaunchPaneLocations observes the current registration before locating its
// blocks, including blocks that have moved to another Rex session.
func (r *Rex) LaunchPaneLocations() (staffing.Down, map[staffing.PaneRef]staffingrex.PaneLocation, error) {
	state, err := r.current()
	if err != nil {
		return staffing.Down{}, nil, err
	}
	plan := state.Staffing().PlanDown()
	if len(plan.Panes()) == 0 {
		return plan, nil, nil
	}
	view, err := r.readDownView()
	if err != nil {
		return staffing.Down{}, nil, err
	}
	panes, err := launchPaneLocations(plan, view, r.call)
	return plan, panes, err
}

// LaunchPaneLocations resolves the same ownership inventory on the reader's
// existing connection, retaining the registered session's observed layout.
func (r *RexReader) LaunchPaneLocations(ctx context.Context, state staffingfile.Reading) (map[staffing.PaneRef]staffingrex.PaneLocation, error) {
	return rexRead(ctx, r, func(ctx context.Context, feed *rexFeed) (map[staffing.PaneRef]staffingrex.PaneLocation, error) {
		var view rexView
		if current := feed.views[state.Launch().Workspace.ID]; current != nil {
			if current.err != nil {
				return nil, current.err
			}
			view = current.view
		}
		return launchPaneLocations(state.Staffing().PlanDown(), view, func(method string, in, out any) error {
			return feed.call(ctx, method, in, out)
		})
	})
}

func launchPaneLocations(plan staffing.Down, view rexView, call func(string, any, any) error) (map[staffing.PaneRef]staffingrex.PaneLocation, error) {
	locations := make(map[staffing.PaneRef]staffingrex.PaneLocation)
	for _, invocation := range plan.Placements() {
		location, found, err := locateObservedPane(view, invocation.Pane, call)
		if err != nil {
			return nil, err
		}
		if found {
			locations[invocation.Pane] = location
		}
	}
	return locations, nil
}

func locateObservedPane(view rexView, pane staffing.PaneRef, call func(string, any, any) error) (staffingrex.PaneLocation, bool, error) {
	window := staffingrex.PaneWindow(rexclient.SessionView(view), pane)
	if window == "" {
		return locatePane(pane, call)
	}
	session, err := rexid.ParseSession(view.Session)
	if err != nil {
		return staffingrex.PaneLocation{}, false, err
	}
	tab, err := rexid.ParseWindow(window)
	if err != nil {
		return staffingrex.PaneLocation{}, false, err
	}
	return staffingrex.PaneLocation{Session: session, Window: tab}, true, nil
}

func resolveBlockTarget(block rexid.Block, kind string, call func(string, any, any) error) (staffingrex.PaneLocation, bool, error) {
	if block.String() == "" {
		return staffingrex.PaneLocation{}, false, ErrUnbound
	}
	var res struct {
		Results []struct {
			Status string
			Target struct {
				Session string `json:"session_id"`
				Window  string `json:"window_id"`
			}
		}
	}
	req := map[string]any{"kinds": []string{kind}, "queries": []string{block.String()}}
	if err := call("target.resolve", req, &res); err != nil {
		return staffingrex.PaneLocation{}, false, err
	}
	if len(res.Results) != 1 {
		return staffingrex.PaneLocation{}, false, fmt.Errorf("rex target.resolve returned %d results for %s", len(res.Results), block)
	}
	result := res.Results[0]
	switch result.Status {
	case "not_found":
		return staffingrex.PaneLocation{}, false, nil
	case "resolved":
	default:
		return staffingrex.PaneLocation{}, false, fmt.Errorf("rex target.resolve returned status %q for %s", result.Status, block)
	}
	session, err := rexid.ParseSession(result.Target.Session)
	if err != nil {
		return staffingrex.PaneLocation{}, false, err
	}
	location := staffingrex.PaneLocation{Session: session}
	if result.Target.Window != "" {
		location.Window, err = rexid.ParseWindow(result.Target.Window)
		if err != nil {
			return staffingrex.PaneLocation{}, false, err
		}
	}
	return location, true, nil
}

// Workspace resolves a Rex session by ID.
func (s Start) Workspace(raw string) (staffingrex.Workspace, error) {
	r := s.driver
	id, err := rexid.ParseSession(raw)
	if err != nil || id != r.session {
		return staffingrex.Workspace{}, ErrUnbound
	}
	v, err := r.readView(id)
	return staffingrex.Workspace{ID: id.String(), Label: v.Label}, err
}

// Begin waits for the pane to report an agent owner.
func (r *Rex) Begin(pane name.PaneID, timeout int) error {
	block, err := rexid.ParseBlock(pane.String())
	if err != nil {
		return err
	}
	a, err := r.placement(pane)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.ctx, time.Duration(timeout)*time.Millisecond)
	defer cancel()
	check := *r
	check.ctx = ctx
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	for {
		state, err := check.readiness(block, a.Kind)
		if err != nil {
			return err
		}
		switch state {
		case rexclient.StatusIdle, rexclient.StatusDone:
			return nil
		case rexclient.StatusBlocked:
			return &staffingrex.Failure{Kind: staffingrex.StartupQuestion, Cause: errors.New("blocked during startup")}
		case rexclient.StatusAbsent, rexclient.StatusUnknown, rexclient.StatusWorking, rexclient.StatusError:
			// Keep waiting for a usable startup report.
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

func (r *Rex) readiness(block rexid.Block, kind agentkind.Kind) (rexclient.Status, error) {
	proc, err := r.process(block)
	if err != nil {
		return rexclient.StatusAbsent, err
	}
	if proc.LastExit != nil {
		return rexclient.StatusAbsent, fmt.Errorf("rex program exited: %d", proc.LastExit.Code)
	}
	states, err := r.statuses(block)
	if err != nil {
		return rexclient.StatusAbsent, err
	}
	s := matchRexStatus(proc, states, kind)
	return harness.Lookup(kind).Ready(s.status, func() (string, error) { return r.capture(block) })
}
