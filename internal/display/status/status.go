// Package status renders the lines and annotations returned by Turn-taking.
package status

import (
	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/turntaking"
)

// Row is the text and wire reading of one member or worker.
type Row struct {
	Name, State, WireState string
	Live, Worker           bool
	UnchangedMinutes       *int
	Recovery               *MemberRecovery
	Session                *Session
	text                   string
}

// MemberRecovery is the machine-readable recovery observation for a status row.
type MemberRecovery struct {
	Phase     string `json:"phase"`
	Reason    string `json:"reason,omitempty"`
	SessionID string `json:"session_id,omitempty"`
}

// Session identifies a member's observed session after its pane moves.
type Session struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// Rows projects the domain's ordered status lines.
func Rows(reading turntaking.StatusReading) []Row {
	rows := make([]Row, 0, len(reading.Rows))
	for _, line := range reading.Rows {
		rows = append(rows, rowOf(line))
	}
	return rows
}

func rowOf(line turntaking.StatusLine) Row {
	row := Row{Name: line.Name, State: line.Report, WireState: line.Report,
		Live: line.Live, Worker: line.Worker, UnchangedMinutes: line.UnchangedMinutes, text: line.Report}
	switch line.Mark {
	case turntaking.StatusReported:
	case turntaking.StatusAbsent:
		row.WireState = i18n.T("status.not_live")
		row.text = row.WireState
	case turntaking.StatusUnchanged:
		row.text = i18n.Tf("status.unchanged", *line.UnchangedMinutes)
	case turntaking.StatusPermission:
		row.text += i18n.T("status.blocked_suffix")
	}
	if observed := line.Recovery; observed != nil {
		phase := observed.Phase
		row.Recovery = &MemberRecovery{Phase: display.RecoveryPhaseValue(phase.Kind()), Reason: display.RecoveryReasonValue(phase.Reason()),
			SessionID: string(observed.Conversation)}
		if text := display.RecoveryPhaseText(phase, observed.Disposition); text != "" {
			row.text = text
		}
	}
	if line.Worker {
		row.text += i18n.T("status.worker_suffix")
	}
	if session := line.Session; session != nil {
		row.Session = &Session{ID: session.ID, Label: session.Label}
		row.text += i18n.Tf("status.pane_session", session.Label)
	}
	return row
}

// Text returns the rendered status line value.
func (r Row) Text() string { return r.text }

// MoveHint renders the first return hint selected in the status reading.
func MoveHint(reading turntaking.StatusReading) string {
	if target := reading.MovedSession; target != nil {
		return display.ReturnWindowHint(target.Label, target.Window, target.ID, target.ReturnTo)
	}
	return ""
}
