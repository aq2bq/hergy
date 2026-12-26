package rexadapter

import (
	"slices"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/staffing"

	domainname "github.com/aq2bq/hergy/internal/domain/name"

	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

// Running is a registered launch observed through one or more owned panes.
type Running struct {
	State    staffingfile.Reading
	Instance domainname.InstanceRef
	Template string
	TabID    string
	Project  domainplace.Project
}

// RunningLaunch projects a launch when an owned block is visible.
func RunningLaunch(state staffingfile.Reading, panes []Pane) (Running, bool) {
	if state.Generation() == "" {
		return Running{}, false
	}
	owned := state.Staffing().PlanDown().Panes()
	for _, pane := range panes {
		if slices.Contains(owned, staffing.PaneRef(pane.ID)) {
			run := RegisteredRun(state)
			run.TabID = pane.TabID
			return run, true
		}
	}
	return Running{}, false
}

// MemberAgents finds live members in the tab whose label exactly names the run.
func MemberAgents(tabs []InstanceTab, name domainname.Seen) []domainname.Seen {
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

// MemberPanes is the panes hergy named for one team instance in the tab labelled for it:
// the panes that are still there after their agent ended (d-da92).
func MemberPanes(tabs []InstanceTab, name domainname.Seen) []domainname.Seen {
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

// FindRunning returns the running team instance with this name.
func FindRunning(running []Running, name string) (Running, bool) {
	for _, teamInstance := range running {
		if teamInstance.Instance.String() == name {
			return teamInstance, true
		}
	}
	return Running{}, false
}

// InstanceAgents keeps only live observations of this launch's current invocations.
func InstanceAgents(launch *staffing.Launch, agents []Agent) []Agent {
	if launch == nil {
		return nil
	}
	var live []Agent
	for _, agent := range agents {
		if current, ok := launch.Agent(agent.Name.String()); ok && current.Ref.Pane == staffing.PaneRef(agent.PaneID) {
			live = append(live, agent)
		}
	}
	return live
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

// RunFromTemplate finds a visible run started from the selected template.
func RunFromTemplate(runs []Running, template domainplace.Project) (Running, bool) {
	for _, run := range runs {
		if run.State.Launch().TeamYAML.Compare(template) == domainplace.Same {
			return run, true
		}
	}
	return Running{}, false
}
