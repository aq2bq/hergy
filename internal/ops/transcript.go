package ops

import (
	"context"
	"errors"
	"io/fs"
	"slices"
	"time"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/agentcli/transcript"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/team"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/statefile/sessionlog"
)

// TranscriptInput selects a team's recorded run. Run zero selects the last run.
type TranscriptInput struct {
	Team domainname.TeamName
	Run  int
	Now  func() time.Time
}

// TranscriptResult contains the selected run, ordered rows and session reports.
type TranscriptResult struct {
	Team     string              `json:"team"`
	Run      int                 `json:"run"`
	Rows     []TranscriptRow     `json:"rows"`
	Sessions []TranscriptSession `json:"sessions"`
}

// TranscriptRow presents one event and identifies its session within the result.
type TranscriptRow struct {
	Time    time.Time       `json:"time"`
	Name    string          `json:"name"`
	Kind    transcript.Kind `json:"kind"`
	Body    string          `json:"body"`
	Session int             `json:"session"`
}

// TranscriptSession reports each association, even when it yields no rows.
type TranscriptSession struct {
	Session     int    `json:"session"`
	Name        string `json:"name"`
	Worker      bool   `json:"worker"`
	Agent       string `json:"agent,omitempty"`
	ID          string `json:"id,omitempty"`
	Reason      string `json:"reason,omitempty"`
	Before      int    `json:"before"`
	After       int    `json:"after"`
	NoTimestamp int    `json:"no_timestamp"`
	Malformed   int    `json:"malformed"`
}

// Incomplete reports whether a session or a row could not be read.
func (r TranscriptResult) Incomplete() bool {
	return slices.ContainsFunc(r.Sessions, func(s TranscriptSession) bool {
		return s.Reason != "" || s.NoTimestamp != 0 || s.Malformed != 0
	})
}

// ReadTranscript reads native logs for the exact sessions associated with one run.
func ReadTranscript(ctx context.Context, in TranscriptInput) (TranscriptResult, error) {
	now := operationTime(in.Now)
	log, err := openSessionLog()
	if err != nil {
		return TranscriptResult{}, err
	}
	history, err := log.History(in.Team)
	if err != nil {
		return TranscriptResult{}, err
	}
	runs := history.Runs
	if len(runs) == 0 && len(history.Unassigned) == 0 {
		return TranscriptResult{}, i18n.Errorf("transcript.no_team", in.Team.String())
	}
	run := in.Run
	if run == 0 {
		run = len(runs)
	}
	result := TranscriptResult{Team: in.Team.String(), Run: run, Rows: []TranscriptRow{}, Sessions: []TranscriptSession{}}
	if len(runs) == 0 {
		result.Sessions = append(result.Sessions, TranscriptSession{Session: 1, Name: result.Team, Reason: "format"})
		return result, nil
	}
	if run < 1 || run > len(runs) {
		return result, i18n.Errorf("transcript.no_run", in.Team.String(), run)
	}
	archive := runs[run-1]
	live := transcriptLive{ctx: ctx, at: now}
	selected := transcriptCandidates(history.Team, archive, &live)
	if len(archive.Damaged) != 0 || len(selected) == 0 {
		if len(selected) == 0 {
			selected = []transcriptCandidate{{name: result.Team, reason: string(sessionlog.StartFailed)}}
		}
		if len(archive.Damaged) != 0 {
			for i := range selected {
				selected[i].reason = "format"
			}
		}
	}
	competitors, err := transcriptCompetitors(log, history, archive.Generation, selected, &live)
	if err != nil {
		return result, err
	}
	result.read(ctx, selected, competitors)
	slices.SortStableFunc(result.Rows, func(a, b TranscriptRow) int { return a.Time.Compare(b.Time) })
	return result, ctx.Err()
}

type transcriptCandidate struct {
	name   string
	use    staffing.ConversationUse
	window transcript.Window
	reason string
}

func transcriptCandidates(team domainname.TeamName, archive sessionlog.ArchivedRun, live *transcriptLive) []transcriptCandidate {
	var out []transcriptCandidate
	for _, attempt := range sessionlog.Attempts(archive.Records, archive.Generation) {
		start := attempt.Start
		candidate := transcriptCandidate{name: start.Name}
		candidate.use.Owner = staffing.ConversationOwnerInference{
			Team: team.String(), Generation: archive.Generation, Agent: start.Agent, Worker: start.Worker,
		}
		if candidate.name == "" {
			candidate.name = start.Agent
		}
		if start.RequestedAt != nil {
			candidate.use.Start = *start.RequestedAt
		}
		refs, reason := attemptReferences(attempt)
		if len(refs) == 0 {
			candidate.reason = reason
			out = append(out, candidate)
			continue
		}
		candidate.use.End = live.end(team, attempt)
		candidate.window, candidate.reason = transcriptWindow(candidate.use.Start, candidate.use.End)
		candidate.use.Complete = candidate.reason == ""
		for _, id := range refs {
			candidate.use.Key = staffing.ConversationKey(id)
			out = append(out, candidate)
		}
	}
	return out
}

func attemptReferences(attempt sessionlog.Attempt) ([]sessionlog.SessionID, string) {
	var refs []sessionlog.SessionID
	reason := sessionlog.Missing
	for _, observation := range attempt.Observations {
		if id, ok := observation.SessionID(); ok {
			if !slices.Contains(refs, id) {
				refs = append(refs, id)
			}
		} else if observation.Reason != "" {
			reason = observation.Reason
		} else if observation.Reference != nil {
			reason = sessionlog.InvalidReference
		}
	}
	return refs, string(reason)
}

func transcriptWindow(start, end time.Time) (transcript.Window, string) {
	window, err := transcript.NewWindow(start, end)
	switch {
	case errors.Is(err, transcript.ErrMissingStart):
		return window, "missing_start"
	case err != nil:
		return window, "unknown_end"
	default:
		return window, ""
	}
}

type transcriptCompetition struct {
	uses   []staffing.ConversationUse
	damage []staffing.ConversationDamage
}

func transcriptCompetitors(log sessionlog.Log, selectedHistory sessionlog.History, generation string, selected []transcriptCandidate, live *transcriptLive) (transcriptCompetition, error) {
	wanted := make(map[staffing.ConversationKey]bool)
	for _, s := range selected {
		if s.reason == "" {
			wanted[s.use.Key] = true
		}
	}
	if len(wanted) == 0 {
		return transcriptCompetition{}, nil
	}
	names, err := log.Teams()
	if err != nil {
		return transcriptCompetition{}, err
	}
	var out transcriptCompetition
	for _, candidate := range selected {
		out.uses = append(out.uses, candidate.use)
	}
	for _, name := range names {
		history := selectedHistory
		if name != selectedHistory.Team {
			history, err = log.History(name)
			if err != nil {
				return transcriptCompetition{}, err
			}
		}
		out.addDamage(history.Unassigned, staffing.ConversationDamage{})
		for _, other := range history.Runs {
			if name == selectedHistory.Team && other.Generation == generation {
				continue
			}
			if len(other.Damaged) != 0 {
				var damage staffing.ConversationDamage
				if slices.Contains(other.Damaged, sessionlog.SessionID{}) {
					damage = transcriptRunDamage(name, other, live)
				}
				out.addDamage(other.Damaged, damage)
			}
			for _, candidate := range transcriptCandidates(name, other, live) {
				if wanted[candidate.use.Key] {
					out.uses = append(out.uses, candidate.use)
				}
			}
		}
	}
	return out, nil
}

func (c *transcriptCompetition) addDamage(refs []sessionlog.SessionID, damage staffing.ConversationDamage) {
	for _, ref := range refs {
		damage.Key = staffing.ConversationKey(ref)
		c.damage = append(c.damage, damage)
	}
}

// transcriptRunDamage uses the entire recorded run, including the part after
// a damaged line. Missing boundaries leave the damage unbounded.
func transcriptRunDamage(name domainname.TeamName, archive sessionlog.ArchivedRun, live *transcriptLive) staffing.ConversationDamage {
	var start, end time.Time
	for _, record := range archive.Records {
		if record.Phase == sessionlog.Began && !record.At.IsZero() && (start.IsZero() || record.At.Before(start)) {
			start = record.At
		}
	}
	for _, attempt := range sessionlog.Attempts(archive.Records, archive.Generation) {
		if attempt.Start.Reason == sessionlog.StartFailed {
			continue
		}
		from := attempt.Start.RequestedAt
		to := live.end(name, attempt)
		if from == nil || from.IsZero() || to.IsZero() || to.Before(*from) {
			return staffing.ConversationDamage{}
		}
		if start.IsZero() || from.Before(start) {
			start = *from
		}
		if to.After(end) {
			end = to
		}
	}
	if live.running(name, archive.Generation) && live.at.After(end) {
		end = live.at
	}
	_, err := transcript.NewWindow(start, end)
	return staffing.ConversationDamage{Start: start, End: end, Bounded: err == nil}
}

func (r *TranscriptResult) read(ctx context.Context, selected []transcriptCandidate, competitors transcriptCompetition) {
	read := make(map[staffing.ConversationKey]transcriptRead)
	for _, candidate := range selected {
		note := TranscriptSession{Session: len(r.Sessions) + 1, Name: candidate.name, Worker: candidate.use.Owner.Worker,
			Agent: candidate.use.Key.Agent, ID: candidate.use.Key.Value, Reason: candidate.reason}
		if note.Reason == "" {
			note.Reason = string(staffing.ConversationConflict(candidate.use, competitors.uses, competitors.damage, 0))
		}
		if note.Reason == "" {
			note = r.readCandidate(ctx, read, candidate, note, competitors)
		}
		r.Sessions = append(r.Sessions, note)
	}
}

type transcriptRead struct {
	records transcript.Records
	err     error
	windows []transcript.Window
}

func (r *TranscriptResult) readCandidate(ctx context.Context, cache map[staffing.ConversationKey]transcriptRead, candidate transcriptCandidate, note TranscriptSession, competitors transcriptCompetition) TranscriptSession {
	ref := candidate.use.Key
	read, ok := cache[ref]
	if !ok {
		read.records, read.err = harness.ReadTranscript(ctx, ref.Agent, ref.Kind, ref.Value)
		cache[ref] = read
	}
	note.Malformed, note.NoTimestamp = read.records.Malformed, read.records.NoTimestamp
	if read.err != nil {
		note.Reason = transcriptReadFailure(read.err)
		return note
	}
	if read.records.Precision > 0 {
		if reason := staffing.ConversationConflict(candidate.use, competitors.uses, competitors.damage, read.records.Precision); reason != "" {
			note.Reason = string(reason)
			return note
		}
	}
	limited, excluded := candidate.window.Limit(read.records)
	note.Before, note.After = excluded.Before, excluded.After
	note.Malformed, note.NoTimestamp = limited.Malformed, limited.NoTimestamp
	for _, event := range limited.Events {
		if slices.ContainsFunc(read.windows, func(w transcript.Window) bool { return w.Contains(event.At, read.records.Precision) }) {
			continue
		}
		r.Rows = append(r.Rows, TranscriptRow{Time: event.At, Name: note.Name, Kind: event.Kind, Body: event.Body, Session: note.Session})
	}
	read.windows = append(read.windows, candidate.window)
	cache[ref] = read
	return note
}

func transcriptReadFailure(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "not_found"
	case errors.Is(err, transcript.ErrFormat):
		return "format"
	case errors.Is(err, transcript.ErrUnsupported):
		return "unsupported"
	default:
		return "read_error"
	}
}

// transcriptLive only supplies an end for a still registered run and the
// exact live pane named for the attempt.
type transcriptLive struct {
	ctx  context.Context
	at   time.Time
	read *session
}

func (l *transcriptLive) end(name domainname.TeamName, attempt sessionlog.Attempt) time.Time {
	if end := attempt.End(time.Time{}); !end.IsZero() {
		return end
	}
	return attempt.End(l.confirm(name, attempt.Start))
}

func (l *transcriptLive) current(name domainname.TeamName, generation string) *session {
	if l.read == nil {
		read := readSession(l.ctx)
		l.read = &read
	}
	if l.read.Err != nil {
		return nil
	}
	read, ok := l.read.ByTeam[name.String()]
	if !ok || read.state.Generation().String() != generation {
		return nil
	}
	return &read
}

func (l *transcriptLive) running(name domainname.TeamName, generation string) bool {
	read := l.current(name, generation)
	return read != nil && slices.ContainsFunc(read.Tabs, func(tab team.Tab) bool {
		return tab.Label.String() == name.String() || domainname.IsWorkerTab(tab.Label, name.Observation())
	})
}

func (l *transcriptLive) confirm(name domainname.TeamName, start sessionlog.Record) time.Time {
	read := l.current(name, start.Generation)
	if read == nil || !read.AgentsRead || start.Pane == "" {
		return time.Time{}
	}
	label := name.String()
	if start.Worker {
		worker, err := domainname.ParseWorkerName(start.Name)
		if err != nil {
			return time.Time{}
		}
		label = name.WorkerTab(worker).String()
	}
	tab := ""
	for _, t := range read.Tabs {
		if t.Label.String() == label {
			if tab != "" {
				return time.Time{}
			}
			tab = t.ID
		}
	}
	if tab == "" {
		return time.Time{}
	}
	for _, agent := range read.Agents {
		if agent.TabID == tab && agent.PaneID == start.Pane && agent.Name.String() == start.Agent && agent.Kind == agentkind.FromRecord(start.Kind) {
			return l.at
		}
	}
	return time.Time{}
}
