package rexadapter

import (
	"time"

	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/words"
)

// Workspace is the terminal container for a team instance’s tabs. On Rex it is a session.
type Workspace struct {
	ID, Label string
	Focused   bool
}

// Tab describes a tab in one terminal workspace.
type Tab struct {
	ID          string
	Label       domainname.Seen
	WorkspaceID string
}

// Pane describes a terminal pane in its tab.
type Pane struct {
	ID    domainname.PaneID
	Label domainname.Seen
	TabID string
	Cwd   domainplace.Seen
}

// PaneLocation is a block's current Rex session and window. A detached block
// belongs to a session without a window.
type PaneLocation struct {
	Session rexid.Session
	Window  rexid.Window
}

// Agent is a live observation. An unknown status does not imply absence.
type Agent struct {
	Name     domainname.Seen
	Kind     agentkind.Kind
	Status   string
	PaneID   domainname.PaneID
	TabID    string
	Session  SeenSession
	Seq      int // native order where available; never proof that a turn ended
	Title    string
	StatusAt time.Time // native report time when available
}

// RexStatus reads this agent’s program report without altering its wire name.
func (a Agent) RexStatus() rexclient.Status { return rexclient.ParseStatus(a.Status) }

// Check verifies the live agent still is the member the config describes, and
// is not in the middle of work.
func (a Agent) Check(name string, kind agentkind.Kind) error {
	if a.Name.String() != name || a.Kind != kind {
		return i18n.Errorf("error.live_mismatch", name)
	}
	return a.CheckLive(name)
}

// CheckLive verifies the live agent is the member and is not in the middle of
// work, without comparing the kind. refresh reads the settings again first, so
// the live agent is still running the kind those settings had before an edit;
// requiring the new kind here would block the very refresh that applies it.
func (a Agent) CheckLive(name string) error {
	switch staffing.CheckLiveReplacement(name, a.Name.String(), MemberReadiness(a.RexStatus())) {
	case staffing.ReplacementWrongMember:
		return i18n.Errorf("error.live_name_mismatch", name)
	case staffing.LiveReplacementAllowed:
	case staffing.ReplacementAgentNotReady:
		return words.Errorf("refresh.state", i18n.English, name, a.Status)
	}
	return nil
}

// SeenSession is an observation. Only sessionlog can bind it to an attempt.
type SeenSession struct{ source, agent, kind, value string }

// ObserveSession holds a native reference until its owning attempt is known.
func ObserveSession(source, agent, kind, value string) SeenSession {
	return SeenSession{source, agent, kind, value}
}

// Parts returns the fields for session logging.
func (s SeenSession) Parts() (source, agent, kind, value string) {
	return s.source, s.agent, s.kind, s.value
}
