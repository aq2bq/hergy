package rexadapter

import (
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
)

// TeamTab is a Rex window and the agents, named panes and working directories read
// with it. Membership and cleanup use the contents; identity uses its label.
type TeamTab struct {
	ID          string
	Label       domainname.Seen
	WorkspaceID string
	Agents      []domainname.Seen
	// Panes are the labels of the panes hergy named in this tab. A pane a person
	// opened has no label.
	Panes []domainname.Seen
	// PaneDirs is where the panes stand, one directory per named pane. It is
	// used for leftover worktree reporting, never for team identity.
	PaneDirs []domainplace.Seen
}

// CollectTeamTabs pairs Rex's tabs with the names of the live agents and of the named
// panes in each, which is what tells hergy's own tabs apart: hergy names a
// member's agent and pane "<team>-<member>". A pane that is there without its
// agent still says the tab is the team's (d-da92).
func CollectTeamTabs(tabs []Tab, agents []Agent, panes []Pane) []TeamTab {
	inTab := map[string][]domainname.Seen{}
	for _, agent := range agents {
		if agent.Name.String() != "" && agent.TabID != "" {
			inTab[agent.TabID] = append(inTab[agent.TabID], agent.Name)
		}
	}
	panesInTab := map[string][]domainname.Seen{}
	dirsInTab := map[string][]domainplace.Seen{}
	for _, pane := range panes {
		if pane.Label.String() != "" && pane.TabID != "" {
			panesInTab[pane.TabID] = append(panesInTab[pane.TabID], pane.Label)
			dirsInTab[pane.TabID] = append(dirsInTab[pane.TabID], pane.Cwd)
		}
	}
	out := make([]TeamTab, 0, len(tabs))
	for _, tab := range tabs {
		out = append(out, TeamTab{
			ID: tab.ID, Label: tab.Label, WorkspaceID: tab.WorkspaceID,
			Agents: inTab[tab.ID], Panes: panesInTab[tab.ID], PaneDirs: dirsInTab[tab.ID],
		})
	}
	return out
}
