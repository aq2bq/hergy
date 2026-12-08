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
	"github.com/aq2bq/hergy/internal/ops/internal/transcript"
)

// TranscriptInput selects a team's recorded run. Run zero selects the last run.
type TranscriptInput struct {
	Team domainname.TeamName
	Run  int
	Port Port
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
	if len(runs) == 0 && !history.Unassigned {
		return TranscriptResult{}, i18n.Errorf("transcript.no_team", in.Team.String())
	}
	run := in.Run
	if run == 0 {
		run = len(runs)
	}
	result := TranscriptResult{Team: in.Team.String(), Run: run, Rows: []TranscriptRow{}, Sessions: []TranscriptSession{}}
	if history.Unassigned {
		result.Sessions = append(result.Sessions, TranscriptSession{Session: 1, Name: result.Team, Reason: "format"})
		return result, nil
	}
	if run < 1 || run > len(runs) {
		return result, i18n.Errorf("transcript.no_run", in.Team.String(), run)
	}
	archive := runs[run-1]
	live := transcriptLive{port: in.Port, at: now}
	selected := transcriptCandidates(history.Team, archive, &live)
	if archive.Damaged || len(selected) == 0 {
		if len(selected) == 0 {
			selected = []transcriptCandidate{{name: result.Team, reason: string(sessionlog.StartFailed)}}
		}
		if archive.Damaged {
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
	team, generation, name, herdr string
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
			herdr: start.Herdr, worker: start.Worker, end: attempt.End(time.Time{})}
		if candidate.name == "" {
			candidate.name = start.Herdr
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
		if candidate.end.IsZero() && !archive.Damaged {
			candidate.end = attempt.End(live.confirm(team, start))
		}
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

func transcriptCompetitors(log sessionlog.Log, selectedHistory sessionlog.History, generation string, selected []transcriptCandidate, live *transcriptLive) ([]transcriptCandidate, error) {
	wanted := make(map[sessionlog.SessionID]bool)
	for _, s := range selected {
		if s.reason == "" {
			wanted[s.ref] = true
		}
	}
	if len(wanted) == 0 {
		return nil, nil
	}
	names, err := log.Teams()
	if err != nil {
		return nil, err
	}
	out := slices.Clone(selected)
	for _, name := range names {
		history := selectedHistory
		if name != selectedHistory.Team {
			history, err = log.History(name)
			if err != nil {
				return nil, err
			}
		}
		for _, other := range history.Runs {
			if name == selectedHistory.Team && other.Generation == generation {
				continue
			}
			for _, candidate := range transcriptCandidates(name, other, live) {
				if wanted[candidate.ref] {
					out = append(out, candidate)
				}
			}
		}
	}
	return out, nil
}

func (c transcriptCandidate) conflictReason(others []transcriptCandidate) string {
	var uncertain string
	for _, other := range others {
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
			uncertain = other.reason
		}
	}
	return uncertain
}

func (c transcriptCandidate) sameOwner(other transcriptCandidate) bool {
	return c.team == other.team && c.generation == other.generation && c.herdr == other.herdr && c.worker == other.worker
}

func (r *TranscriptResult) read(ctx context.Context, locations transcript.Locations, selected, competitors []transcriptCandidate) {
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
	port   Port
	at     time.Time
	states map[domainname.TeamName]runningstate.State
	read   *session
}

func (l *transcriptLive) confirm(name domainname.TeamName, start sessionlog.Record) time.Time {
	if l.states == nil {
		l.states = make(map[domainname.TeamName]runningstate.State)
		for _, state := range currentTeamStates() {
			l.states[state.Name()] = state
		}
	}
	state, ok := l.states[name]
	if !ok || state.Generation().String() != start.Generation || start.Pane == "" {
		return time.Time{}
	}
	if l.read == nil {
		read := readSession(l.port)
		l.read = &read
	}
	if l.read.Err != nil || !l.read.AgentsRead {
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
	for _, t := range l.read.Tabs {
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
	for _, agent := range l.read.Agents {
		if agent.TabID == tab && agent.PaneID == start.Pane && agent.Name.String() == start.Herdr && agent.Kind == start.Kind {
			return l.at
		}
	}
	return time.Time{}
}
