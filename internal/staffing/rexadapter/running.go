package rexadapter

import (
	domainplace "github.com/aq2bq/hergy/internal/domain/place"

	domainname "github.com/aq2bq/hergy/internal/domain/name"

	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

// Running is a registered run with an exactly matching Rex window. State
// supplies the definition and project even while the tab is still empty.
type Running struct {
	State      staffingfile.Reading
	Team       domainname.TeamRef
	Definition string
	TabID      string
	Project    domainplace.Project
}

// RunningTeams intersects registered run state with exact tab labels. A new
// tab belongs to its run even before a pane is named or an agent starts.
func RunningTeams(tabs []TeamTab, states []staffingfile.Reading) []Running {
	byName := make(map[string]staffingfile.Reading, len(states))
	for _, state := range states {
		byName[state.Name().String()] = state
	}
	seen := map[string]bool{}
	var out []Running
	for _, tab := range tabs {
		state, exists := byName[tab.Label.String()]
		if !exists || seen[tab.Label.String()] {
			continue
		}
		launch := state.Staffing()
		if !launch.MatchesTab(tab.WorkspaceID, tab.Label.String()) {
			continue
		}
		seen[tab.Label.String()] = true
		out = append(out, Running{Team: state.Name().Ref(), Definition: launch.Definition(), Project: state.Launch().Project, TabID: tab.ID, State: state})
	}
	return out
}

// MemberAgents finds live members in the tab whose label exactly names the run.
func MemberAgents(tabs []TeamTab, name domainname.Seen) []domainname.Seen {
	var out []domainname.Seen
	for _, tab := range tabs {
		if tab.Label.String() != name.String() {
			continue
		}
		for _, agent := range tab.Agents {
			if domainname.BelongsTo(agent, name) {
				out = append(out, agent)
			}
		}
	}
	return out
}

// MemberPanes is the panes hergy named for one team in the tab labelled for it:
// the panes that are still there after their agent ended (d-da92).
func MemberPanes(tabs []TeamTab, name domainname.Seen) []domainname.Seen {
	var out []domainname.Seen
	for _, tab := range tabs {
		if tab.Label.String() != name.String() {
			continue
		}
		for _, pane := range tab.Panes {
			if domainname.BelongsTo(pane, name) {
				out = append(out, pane)
			}
		}
	}
	return out
}

// FindRunning returns the running team with this name.
func FindRunning(running []Running, name string) (Running, bool) {
	for _, team := range running {
		if team.Team.String() == name {
			return team, true
		}
	}
	return Running{}, false
}

// RunningNames is the team names, in order.
func RunningNames(running []Running) []string {
	names := make([]string, len(running))
	for i, team := range running {
		names[i] = team.Team.String()
	}
	return names
}

// TeamAgents is one team's live agents: the ones Rex names after the team and
// stands in the team's own tab, and the ones in the tabs hergy made for the
// workers the team hired (labelled "worker:<team>/<name>", spec-activity 1). The
// tab is what says whose agent it is: a team named "core" beside a team named
// "core-hotfix" would otherwise take the other's members for its own.
func TeamAgents(tabs []TeamTab, agents []Agent, name domainname.Seen) []Agent {
	wanted := map[string]bool{}
	for _, agent := range MemberAgents(tabs, name) {
		wanted[agent.String()] = true
	}
	for _, tab := range tabs {
		if !domainname.IsWorkerTab(tab.Label, name) {
			continue
		}
		for _, agent := range tab.Agents {
			wanted[agent.String()] = true
		}
	}
	out := make([]Agent, 0, len(wanted))
	for _, agent := range agents {
		if agent.Name.String() != "" && wanted[agent.Name.String()] {
			out = append(out, agent)
		}
	}
	return out
}

// RunInWorkspace returns the registered run occupying this workspace.
func RunInWorkspace(runs []Running, workspace string) (Running, bool) {
	for _, run := range runs {
		if run.State.Launch().Workspace.ID == workspace {
			return run, true
		}
	}
	return Running{}, false
}

// RunFromDefinition finds a visible run started from the selected definition.
func RunFromDefinition(runs []Running, definition domainplace.Project) (Running, bool) {
	for _, run := range runs {
		if run.State.Launch().TeamYAML.Compare(definition) == domainplace.Same {
			return run, true
		}
	}
	return Running{}, false
}
