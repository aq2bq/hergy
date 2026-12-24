// Package status holds each member's or worker's live row and its wording.
// Team judgement belongs to internal/activity, and screen reads are supplied
// by the caller.
package status

import (
	"maps"
	"time"

	domainname "github.com/aq2bq/hergy/internal/domain/name"

	"github.com/aq2bq/hergy/internal/display/status/screenlog"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnrex "github.com/aq2bq/hergy/internal/turntaking/rexadapter"
)

// Row is one member or worker of a team: the name Rex knows it by, the state
// Rex reports for its agent, whether an agent is live under that name, and
// whether the row is a hired worker. Live is false for a member that has no
// agent, so the caller can print it as absent.
//
// Title, PaneID, Role and Kind are what hergy status does not print but the
// WebUI's running-team screen shows: what the agent's terminal says it is
// doing, the pane it runs in, the role a member reads, and the engine (claude,
// opencode) behind it.
//
// Screen and UnchangedMinutes are hergy's own reading of a working member, not
// Rex's: Screen is the hash of the member's terminal (Rex agent read,
// detection source), empty for a member with no live agent and for workers, and
// UnchangedMinutes says how long that screen has stood while the member worked,
// nil when it changed or hergy had not seen it before.
type Row struct {
	Name             string
	State            string
	Live             bool
	Worker           bool
	Title            string
	PaneID           domainname.PaneID
	Role             string
	Kind             string
	Screen           string
	UnchangedMinutes *int
}

// FromObservedRows projects Staffing's status rows and reads the live member screens.
func FromObservedRows(observed []rexadapter.StatusRow, read func(domainname.Seen) (string, error)) []Row {
	rows := make([]Row, 0, len(observed))
	for _, member := range observed {
		row := Row{Name: member.Name.String(), Role: member.Role, Kind: member.Kind.String(),
			State: member.Agent.Status, Live: member.Live, Worker: member.Worker, Title: member.Agent.Title, PaneID: member.Agent.PaneID}
		if member.Live && !member.Worker {
			if screen, err := read(member.Name); err == nil {
				row.Screen = screenlog.Hash(screen)
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// Text is one row's state, as hergy status prints it: the live state with the
// word that state carries ("working" that has stood for a while, "blocked" that
// is waiting for permission), "not running" when no agent is live, and the
// worker mark on a hired worker.
//
//hergy:observation-projection Renders a Rex state as a status label.
func (r Row) Text() string {
	state := r.State
	report := rexclient.ParseStatus(r.State)
	switch {
	case !r.Live:
		state = i18n.T("status.not_live")
	case report == rexclient.StatusWorking && r.UnchangedMinutes != nil:
		state = i18n.Tf("status.unchanged", *r.UnchangedMinutes)
	case report == rexclient.StatusBlocked:
		state += i18n.T("status.blocked_suffix")
	}
	if r.Worker {
		state += i18n.T("status.worker_suffix")
	}
	return state
}

// Counts is how many of the rows are members and how many are workers.
func Counts(rows []Row) (members, workers int) {
	for _, row := range rows {
		if row.Worker {
			workers++
		} else {
			members++
		}
	}
	return members, workers
}

// ObserveScreens supplies the unchanged duration for live working members.
func ObserveScreens(rows []Row, now func() time.Time) {
	log, err := screenlog.Open()
	if err != nil {
		return
	}
	prev, err := log.Read()
	if err != nil {
		return
	}
	if now == nil {
		now = time.Now
	}
	at := now()
	next := make(map[string]screenlog.Entry, len(prev))
	maps.Copy(next, prev)
	for i := range rows {
		row := &rows[i]
		prior := prev[row.Name]
		reading, unchanged := turnrex.ScreenObservation(rexclient.ParseStatus(row.State),
			turntaking.ScreenReading{Hash: prior.Hash, At: prior.At}, row.Screen, row.Live, at)
		if unchanged != nil {
			row.UnchangedMinutes = unchanged
		}
		if reading.Hash != prior.Hash {
			next[row.Name] = screenlog.Entry{Hash: reading.Hash, At: reading.At}
		}
	}
	_ = log.Write(next)
}
