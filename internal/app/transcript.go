package app

import (
	"context"
	"errors"
	"io/fs"
	"slices"
	"sync"
	"time"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/agentcli/transcript"
	"github.com/aq2bq/hergy/internal/display"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"github.com/aq2bq/hergy/internal/staffing/statefile/sessionlog"
)

// TranscriptInput selects a team instance's recorded run. Run zero selects the last run.
type TranscriptInput struct {
	Instance domainname.InstanceName
	Run      int
	Now      func() time.Time
}

// TranscriptResult contains the selected run, ordered rows and session reports.
type TranscriptResult struct {
	Instance string              `json:"team"`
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
	log, err := sessionlog.Open()
	if err != nil {
		return TranscriptResult{}, err
	}
	history, err := log.History(in.Instance)
	if err != nil {
		return TranscriptResult{}, err
	}
	runs := history.Runs
	if len(runs) == 0 && len(history.Unassigned) == 0 {
		return TranscriptResult{}, i18n.Errorf("transcript.no_team", in.Instance.String())
	}
	run := in.Run
	if run == 0 {
		run = len(runs)
	}
	result := TranscriptResult{Instance: in.Instance.String(), Run: run, Rows: []TranscriptRow{}, Sessions: []TranscriptSession{}}
	if len(runs) == 0 {
		result.Sessions = append(result.Sessions, TranscriptSession{Session: 1, Name: result.Instance, Reason: "format"})
		return result, nil
	}
	if run < 1 || run > len(runs) {
		return result, i18n.Errorf("transcript.no_run", in.Instance.String(), run)
	}
	archive := runs[run-1]
	live := transcriptInventory{read: sync.OnceValue(func() session { return readSession(ctx) }), at: now}
	selected := transcriptCandidates(history.Instance, archive, live)
	if len(archive.Damaged) != 0 || len(selected) == 0 {
		if len(selected) == 0 {
			selected = []transcriptCandidate{{name: result.Instance, reason: sessionlog.ReasonCode(sessionlog.StartFailed)}}
		}
		if len(archive.Damaged) != 0 {
			for i := range selected {
				selected[i].reason = "format"
				selected[i].use.Complete = false
			}
		}
	}
	uses := make([]staffing.ConversationUse, 0, len(selected))
	for _, candidate := range selected {
		uses = append(uses, candidate.use)
	}
	competitors, err := log.CompetingConversations(history, archive.Generation, uses,
		sessionlog.ConversationObservations{Invocation: live.confirm, Launch: live.confirmLaunch})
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

func transcriptCandidates(teamInstance domainname.InstanceName, archive sessionlog.ArchivedRun, live transcriptInventory) []transcriptCandidate {
	var out []transcriptCandidate
	for _, entry := range archive.Conversations(teamInstance, live.observe(teamInstance)) {
		candidate := transcriptCandidate{name: entry.Name, use: entry.Use, reason: entry.Reason}
		if candidate.reason == "" {
			candidate.window, candidate.reason = transcriptWindow(entry.Use.Start, entry.Use.End)
		}
		out = append(out, candidate)
	}
	return out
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

func (r *TranscriptResult) read(ctx context.Context, selected []transcriptCandidate, competitors sessionlog.ConversationCompetition) {
	read := make(map[staffing.ConversationKey]transcriptRead)
	for _, candidate := range selected {
		note := TranscriptSession{Session: len(r.Sessions) + 1, Name: candidate.name, Worker: candidate.use.Owner.Worker,
			Agent: candidate.use.Key.Agent, ID: candidate.use.Key.Value, Reason: candidate.reason}
		if note.Reason == "" {
			note.Reason = display.ConversationConflictCode(staffing.ConversationConflict(candidate.use, competitors.Uses, competitors.Damage, 0))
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

func (r *TranscriptResult) readCandidate(ctx context.Context, cache map[staffing.ConversationKey]transcriptRead, candidate transcriptCandidate, note TranscriptSession, competitors sessionlog.ConversationCompetition) TranscriptSession {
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
		if reason := staffing.ConversationConflict(candidate.use, competitors.Uses, competitors.Damage, read.records.Precision); reason != staffing.NoConversationConflict {
			note.Reason = display.ConversationConflictCode(reason)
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

// transcriptInventory supplies the same Rex observation to every history lookup.
type transcriptInventory struct {
	read func() session
	at   time.Time
}

func (l transcriptInventory) observe(name domainname.InstanceName) func(sessionlog.Record) time.Time {
	return func(record sessionlog.Record) time.Time { return l.confirm(name, record) }
}

func (l transcriptInventory) current(name domainname.InstanceName, generation string) *session {
	inventory := l.read()
	if inventory.Err != nil {
		return nil
	}
	read, ok := inventory.ByInstance[name.String()]
	if !ok || read.state.Generation().String() != generation {
		return nil
	}
	return &read
}

func (l transcriptInventory) confirmLaunch(name domainname.InstanceName, generation string) time.Time {
	read := l.current(name, generation)
	if read != nil && slices.ContainsFunc(read.Tabs, func(tab rexadapter.InstanceTab) bool {
		return tab.Label.String() == name.String() || domainname.IsWorkerTab(tab.Label, name.Observation())
	}) {
		return l.at
	}
	return time.Time{}
}

func (l transcriptInventory) confirm(name domainname.InstanceName, start sessionlog.Record) time.Time {
	read := l.current(name, start.Generation)
	if read == nil || !read.AgentsRead {
		return time.Time{}
	}
	tabs := make([]rexadapter.Tab, 0, len(read.Tabs))
	for _, tab := range read.Tabs {
		tabs = append(tabs, rexadapter.Tab{Label: tab.Label, ID: tab.ID, WorkspaceID: tab.WorkspaceID})
	}
	if start.ConfirmsLiveAttempt(name, tabs, read.Agents) {
		return l.at
	}
	return time.Time{}
}
