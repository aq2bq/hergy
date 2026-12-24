package ops

import (
	"context"
	"errors"
	"maps"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/activity"
	"github.com/aq2bq/hergy/internal/ops/internal/host"
	"github.com/aq2bq/hergy/internal/ops/internal/launcher"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	observedname "github.com/aq2bq/hergy/internal/ops/internal/name"
	"github.com/aq2bq/hergy/internal/ops/internal/screenlog"
	"github.com/aq2bq/hergy/internal/ops/internal/status"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
	"github.com/aq2bq/hergy/internal/ops/internal/turns"
)

// StatusRow is one member or worker observed by the status operation.
type StatusRow struct {
	status.Row
	Recovery     *MemberRecovery
	recoveryText string
}

// MemberRecovery is the machine-readable recovery observation for a status row.
type MemberRecovery struct {
	Phase     string `json:"phase"`
	Reason    string `json:"reason,omitempty"`
	SessionID string `json:"session_id,omitempty"`
}

// Text returns the shared status wording for this read row.
func (r StatusRow) Text() string {
	if r.recoveryText != "" {
		if r.Worker {
			return r.recoveryText + i18n.T("status.worker_suffix")
		}
		return r.recoveryText
	}
	return r.Row.Text()
}

// StatusField is an already-resolved turn label and value.
type StatusField struct{ Label, Value string }

// TeamStatus contains every value a CLI or DTO needs to display one team.
type TeamStatus struct {
	Team              RunningTeam
	Rows              []StatusRow
	Members, Workers  int
	Judgement         string
	Turn              []StatusField
	NoWatcher         string
	Watching          bool
	RexResumeWarnings []RexResumeWarning
}

// StatusInput gives status the same unresolved team selection and an injectable clock.
type StatusInput struct {
	MemberInput
	Now func() time.Time
}

// Status reads live teams, rows and turn state and updates screen observations.
func Status(ctx context.Context, in StatusInput) ([]TeamStatus, error) {
	reader, err := openRex(ctx)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	read := observeSession(ctx, reader, in.Team.String())
	if read.Err != nil {
		return nil, read.Err
	}
	var assessment rexResumeAssessment
	if len(read.Runs) > 0 {
		assessment = readRexResumeAssessment(ctx)
	}
	if in.Team.String() != "" {
		r, err := resolveObservedMember(in.MemberInput, read)
		if err != nil {
			if len(read.Runs) > 0 {
				return nil, errors.New(err.Error() + "\n" + i18n.Tf("status.can_down", in.Team.String()))
			}
			return nil, err
		}
		state := read.ByTeam[r.Team.Name.String()].state
		one := RunningTeam{Name: r.Team.Name.Observation(), Definition: r.Team.Definition.Name.String(), Project: in.Env.ProjectRoot, Built: r, state: state}
		result, err := statusTeam(ctx, in, one, read.forRun(state), reader, assessment)
		if err != nil {
			return nil, err
		}
		return []TeamStatus{result}, nil
	}
	running := readRunningTeams(in.Env, read)
	out := make([]TeamStatus, 0, len(running))
	var unavailable []error
	for _, one := range running {
		result, err := statusTeam(ctx, in, one, read.forRun(one.state), reader, assessment)
		if err != nil {
			unavailable = append(unavailable, err)
			continue
		}
		out = append(out, result)
	}
	if len(out) == 0 {
		return out, errors.Join(unavailable...)
	}
	return out, nil
}

func statusTeam(ctx context.Context, in StatusInput, one RunningTeam, read session, reader *host.RexReader, assessment rexResumeAssessment) (TeamStatus, error) {
	out := TeamStatus{Team: one, Watching: read.watching}
	if one.Built == nil {
		return out, nil
	}
	if read.Err != nil {
		return out, read.Err
	}
	tabs := make([]terminal.Tab, 0, len(read.Tabs))
	for _, tab := range read.Tabs {
		tabs = append(tabs, terminal.Tab{Label: tab.Label, ID: tab.ID, WorkspaceID: tab.WorkspaceID})
	}
	rows := launcher.Status(one.Name, one.Built.Starts, read.Agents, tabs, func(member domainname.Seen) (string, error) {
		return reader.Screen(ctx, read.targets[member.String()])
	})
	markStatusScreens(rows, in.Now)
	record := readStatusRecovery(read.state)
	for _, row := range rows {
		out.Rows = append(out.Rows, withStatusRecovery(row, record, read.state))
	}
	out.Members, out.Workers = status.Counts(rows)
	out.RexResumeWarnings = assessment.running(ctx, read, reader)
	turn, watching := readTeamTurn(one.Name, read.watching)
	input := activity.Input{Team: one.Name, Turn: turnInput(turn), Watching: watching, Now: operationTime(in.Now)}
	for _, row := range rows {
		if row.Live {
			input.Agents = append(input.Agents, activity.Agent{Agent: observedname.Observe(row.Name), Status: row.State})
		}
	}
	out.Judgement = activity.Of(input).State.Text()
	if in.Team.String() != "" {
		out.Turn, out.NoWatcher = turnStatus(one.Name, turn, watching)
	}
	return out, nil
}
func markStatusScreens(rows []status.Row, now func() time.Time) {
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
		if row.Screen == "" {
			continue
		}
		entry, seen := prev[row.Name]
		if seen && entry.Hash == row.Screen {
			if row.Live && row.State == "working" {
				minutes := int(at.Sub(entry.At).Minutes())
				row.UnchangedMinutes = &minutes
			}
			continue
		}
		next[row.Name] = screenlog.Entry{Hash: row.Screen, At: at}
	}
	_ = log.Write(next)
}
func turnStatus(name domainname.Seen, st *turns.State, watching bool) ([]StatusField, string) {
	var fields []StatusField
	if st != nil && !st.Since.IsZero() {
		text := ""
		switch {
		case st.Holder == turns.Human:
			why := ""
			if st.Why != "" {
				why = i18n.T("status.turn_why_" + st.Why)
			}
			text = i18n.Tf("status.turn_human", st.From, why)
		case st.Asked[st.Holder].Seq != 0:
			text = i18n.Tf("status.turn_holder_asked", st.Holder, st.From)
		default:
			text = i18n.Tf("status.turn_holder", st.Holder, st.From)
		}
		fields = append(fields, StatusField{Label: i18n.T("status.turn"), Value: text})
		if waits := st.Waits(); len(waits) > 0 {
			fields = append(fields, StatusField{Label: i18n.T("status.turn_waits"), Value: strings.Join(waits, i18n.T("list.separator"))})
		}
	}
	if watching {
		return fields, ""
	}
	return fields, i18n.Tf("status.no_watcher", name)
}
