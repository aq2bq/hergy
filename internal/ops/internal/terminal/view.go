package terminal

import "github.com/aq2bq/hergy/internal/staffing/rexadapter"

// Workspace is the terminal container for a team's tabs.
type Workspace = rexadapter.Workspace

// Tab describes a terminal tab.
type Tab = rexadapter.Tab

// Pane describes a pane in a tab.
type Pane = rexadapter.Pane

// Agent is the live observation of a registered invocation.
type Agent = rexadapter.Agent

// SeenSession is the observed conversation reference.
type SeenSession = rexadapter.SeenSession

// ObserveSession holds a native reference until its invocation is known.
func ObserveSession(source, agent, kind, value string) SeenSession {
	return rexadapter.ObserveSession(source, agent, kind, value)
}
