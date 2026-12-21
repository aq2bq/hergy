package ops

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/harness"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/sessionlog"
	"github.com/aq2bq/hergy/internal/ops/internal/team"
	"github.com/aq2bq/hergy/internal/ops/internal/transcript"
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
	result.read(ctx, transcriptLocations(), selected, competitors)
	slices.SortStableFunc(result.Rows, func(a, b TranscriptRow) int { return a.Time.Compare(b.Time) })
	return result, ctx.Err()
}

type transcriptCandidate struct {
	team, generation, name, agent string
	worker                        bool
	ref                           sessionlog.SessionID
	start, end                    time.Time
	window                        transcript.Window
	reason                        string
}

func transcriptCandidates(team domainname.TeamName, archive sessionlog.ArchivedRun, live *transcriptLive) []transcriptCandidate {
	var out []transcriptCandidate
	for _, attempt := range sessionlog.Attempts(archive.Records, archive.Generation) {
		start := attempt.Start
		candidate := transcriptCandidate{team: team.String(), generation: archive.Generation, name: start.Name,
			agent: start.Agent, worker: start.Worker}
		if candidate.name == "" {
			candidate.name = start.Agent
		}
		if start.RequestedAt != nil {
			candidate.start = *start.RequestedAt
		}
		refs, reason := attemptReferences(attempt)
		if len(refs) == 0 {
			candidate.reason = reason
			out = append(out, candidate)
			continue
		}
		candidate.end = live.end(team, attempt)
		candidate.window, candidate.reason = transcriptWindow(candidate.start, candidate.end)
		for _, id := range refs {
			candidate.ref = id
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
	candidates []transcriptCandidate
	damage     []transcriptDamage
}

type transcriptDamage struct {
	ref    sessionlog.SessionID
	window *transcript.Window
}

func transcriptCompetitors(log sessionlog.Log, selectedHistory sessionlog.History, generation string, selected []transcriptCandidate, live *transcriptLive) (transcriptCompetition, error) {
	wanted := make(map[sessionlog.SessionID]bool)
	for _, s := range selected {
		if s.reason == "" {
			wanted[s.ref] = true
		}
	}
	if len(wanted) == 0 {
		return transcriptCompetition{}, nil
	}
	names, err := log.Teams()
	if err != nil {
		return transcriptCompetition{}, err
	}
	out := transcriptCompetition{candidates: slices.Clone(selected)}
	for _, name := range names {
		history := selectedHistory
		if name != selectedHistory.Team {
			history, err = log.History(name)
			if err != nil {
				return transcriptCompetition{}, err
			}
		}
		out.addDamage(history.Unassigned, nil)
		for _, other := range history.Runs {
			if name == selectedHistory.Team && other.Generation == generation {
				continue
			}
			if len(other.Damaged) != 0 {
				var window *transcript.Window
				if slices.Contains(other.Damaged, sessionlog.SessionID{}) {
					window = transcriptRunWindow(name, other, live)
				}
				out.addDamage(other.Damaged, window)
			}
			for _, candidate := range transcriptCandidates(name, other, live) {
				if wanted[candidate.ref] {
					out.candidates = append(out.candidates, candidate)
				}
			}
		}
	}
	return out, nil
}

func (c *transcriptCompetition) addDamage(refs []sessionlog.SessionID, window *transcript.Window) {
	for _, ref := range refs {
		c.damage = append(c.damage, transcriptDamage{ref: ref, window: window})
	}
}

// transcriptRunWindow uses the entire recorded run, including the part after
// a damaged line. Missing boundaries leave the damage unbounded.
func transcriptRunWindow(name domainname.TeamName, archive sessionlog.ArchivedRun, live *transcriptLive) *transcript.Window {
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
			return nil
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
	window, err := transcript.NewWindow(start, end)
	if err != nil {
		return nil
	}
	return &window
}

func (c transcriptCandidate) conflictReason(others transcriptCompetition) string {
	uncertain := false
	for _, other := range others.candidates {
		if c.ref != other.ref || c.sameOwner(other) {
			continue
		}
		if other.reason == "" && c.window.Overlaps(other.window) {
			return "overlap"
		}
		// An incomplete range is harmless only where its recorded endpoint
		// already rules out concurrent use.
		if other.reason != "" && (other.start.IsZero() || !other.start.After(c.end)) &&
			(other.end.IsZero() || other.end.Before(other.start) || !other.end.Before(c.start)) {
			uncertain = true
		}
	}
	for _, damage := range others.damage {
		if damage.ref == c.ref || (damage.ref == (sessionlog.SessionID{}) &&
			(damage.window == nil || damage.window.Overlaps(c.window))) {
			uncertain = true
		}
	}
	if uncertain {
		return "overlap_unchecked"
	}
	return ""
}

func (c transcriptCandidate) sameOwner(other transcriptCandidate) bool {
	return c.team == other.team && c.generation == other.generation && c.agent == other.agent && c.worker == other.worker
}

func (r *TranscriptResult) read(ctx context.Context, locations transcript.Locations, selected []transcriptCandidate, competitors transcriptCompetition) {
	read := make(map[sessionlog.SessionID]transcriptRead)
	for _, candidate := range selected {
		note := TranscriptSession{Session: len(r.Sessions) + 1, Name: candidate.name, Worker: candidate.worker,
			Agent: candidate.ref.Agent, ID: candidate.ref.Value, Reason: candidate.reason}
		if note.Reason == "" {
			note.Reason = candidate.conflictReason(competitors)
		}
		if note.Reason == "" {
			note = r.readCandidate(ctx, locations, read, candidate, note)
		}
		r.Sessions = append(r.Sessions, note)
	}
}

type transcriptRead struct {
	records transcript.Records
	err     error
	windows []transcript.Window
}

func (r *TranscriptResult) readCandidate(ctx context.Context, locations transcript.Locations, cache map[sessionlog.SessionID]transcriptRead, candidate transcriptCandidate, note TranscriptSession) TranscriptSession {
	ref := candidate.ref
	read, ok := cache[ref]
	if !ok {
		read.records, read.err = locations.Read(ctx, ref.Agent, ref.Kind, ref.Value)
		cache[ref] = read
	}
	note.Malformed, note.NoTimestamp = read.records.Malformed, read.records.NoTimestamp
	if read.err != nil {
		note.Reason = transcriptReadFailure(read.err)
		return note
	}
	limited, excluded := candidate.window.Limit(read.records)
	note.Before, note.After = excluded.Before, excluded.After
	note.Malformed, note.NoTimestamp = limited.Malformed, limited.NoTimestamp
	for _, event := range limited.Events {
		if slices.ContainsFunc(read.windows, func(w transcript.Window) bool { return w.Contains(event.At) }) {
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

func transcriptLocations() transcript.Locations {
	home, _ := os.UserHomeDir()
	claude := os.Getenv("CLAUDE_CONFIG_DIR")
	if claude == "" && home != "" {
		claude = filepath.Join(home, ".claude")
	}
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		data = ""
		if home != "" {
			data = filepath.Join(home, ".local", "share")
		}
	}
	locations := transcript.Locations{Claude: claude, Codex: harness.CodexHome()}
	if data != "" {
		locations.OpenCode = filepath.Join(data, "opencode", "opencode.db")
	}
	return locations
}

// transcriptLive only supplies an end for a still registered run and the
// exact live pane named for the attempt.
type transcriptLive struct {
	ctx    context.Context
	at     time.Time
	states map[domainname.TeamName]runningstate.State
	read   *session
}

func (l *transcriptLive) end(name domainname.TeamName, attempt sessionlog.Attempt) time.Time {
	if end := attempt.End(time.Time{}); !end.IsZero() {
		return end
	}
	return attempt.End(l.confirm(name, attempt.Start))
}

func (l *transcriptLive) current(name domainname.TeamName, generation string) *session {
	if l.states == nil {
		l.states = make(map[domainname.TeamName]runningstate.State)
		for _, state := range currentTeamStates() {
			l.states[state.Name()] = state
		}
	}
	state, ok := l.states[name]
	if !ok || state.Generation().String() != generation {
		return nil
	}
	if l.read == nil {
		read := readSession(l.ctx)
		l.read = &read
	}
	if l.read.Err != nil {
		return nil
	}
	read := l.read.forRun(state)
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
		if agent.TabID == tab && agent.PaneID == start.Pane && agent.Name.String() == start.Agent && agent.Kind == start.Kind {
			return l.at
		}
	}
	return time.Time{}
}
