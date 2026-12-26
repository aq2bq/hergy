package sessionlog

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"testing"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
)

func TestLatestMemberSessionsAfterFailedResume(t *testing.T) {
	firstRun := []resumeLogRow{
		{run: "initial", phase: Began},
		{run: "initial", phase: Started, member: "lead", observed: "lead-before"},
		{run: "initial", phase: Started, member: "builder", observed: "builder-before"},
		{run: "retry", phase: Began},
	}
	for _, tc := range []struct {
		name string
		rows []resumeLogRow
		want map[string]string
	}{
		{
			name: "all members fail",
			rows: []resumeLogRow{
				{run: "retry", phase: Starting, member: "lead", resume: "lead-before"},
				{run: "retry", phase: Started, member: "lead", resume: "lead-before", reason: StartFailed},
			},
			want: map[string]string{"core-lead": "lead-before"},
		},
		{
			name: "one member fails and another is observed",
			rows: []resumeLogRow{
				{run: "retry", phase: Starting, member: "lead", resume: "lead-before"},
				{run: "retry", phase: Started, member: "lead", resume: "lead-before", observed: "lead-after"},
				{run: "retry", phase: Starting, member: "builder", resume: "builder-before"},
				{run: "retry", phase: Started, member: "builder", resume: "builder-before", reason: StartFailed},
			},
			want: map[string]string{"core-lead": "lead-after", "core-builder": "builder-before"},
		},
		{
			name: "interrupted while starting",
			rows: []resumeLogRow{
				{run: "retry", phase: Starting, member: "lead", resume: "lead-before"},
			},
			want: map[string]string{"core-lead": "lead-before"},
		},
		{
			name: "older failed record has no resume reference",
			rows: []resumeLogRow{
				{run: "retry", phase: Started, member: "lead", reason: StartFailed},
			},
			want: map[string]string{"core-lead": ""},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkResumeHistory(t, append(firstRun, tc.rows...), tc.want)
		})
	}
}

func TestLatestMemberSessionsKeepsFreshConversationBoundary(t *testing.T) {
	firstRun := []resumeLogRow{
		{run: "initial", phase: Began},
		{run: "initial", phase: Started, member: "lead", observed: "old-conversation"},
		{run: "fresh", phase: Began},
		{run: "fresh", phase: Starting, member: "lead"},
	}
	t.Run("fresh conversation observed", func(t *testing.T) {
		checkResumeHistory(t, append(firstRun,
			resumeLogRow{run: "fresh", phase: Started, member: "lead", observed: "new-conversation"},
		), map[string]string{"core-lead": "new-conversation"})
	})
	t.Run("fresh conversation unobserved", func(t *testing.T) {
		checkResumeHistory(t, append(firstRun,
			resumeLogRow{run: "fresh", phase: Started, member: "lead", reason: Missing},
		), map[string]string{"core-lead": ""})
	})
	t.Run("failed resume of the fresh conversation", func(t *testing.T) {
		checkResumeHistory(t, append(firstRun,
			resumeLogRow{run: "fresh", phase: Started, member: "lead", observed: "new-conversation"},
			resumeLogRow{run: "retry", phase: Began},
			resumeLogRow{run: "retry", phase: Starting, member: "lead", resume: "new-conversation"},
			resumeLogRow{run: "retry", phase: Started, member: "lead", resume: "new-conversation", reason: StartFailed},
		), map[string]string{"core-lead": "new-conversation"})
	})
}

func TestResumeKeepsPlannedConversationsAfterPartialBoot(t *testing.T) {
	planned := map[string]SessionID{
		"core-lead":    {Agent: "codex", Kind: "id", Value: "lead-before"},
		"core-builder": {Agent: "codex", Kind: "id", Value: "builder-before"},
	}
	rows := []resumeLogRow{
		{run: "initial", phase: Started, member: "lead", observed: "lead-before"},
		{run: "initial", phase: Started, member: "builder", observed: "builder-before"},
		{run: "retry", phase: Began, planned: planned},
		{run: "retry", phase: Started, member: "lead", resume: "lead-before", observed: "lead-after"},
	}
	checkResumeHistory(t, rows, map[string]string{"core-lead": "lead-before", "core-builder": "builder-before"})
}

type resumeLogRow struct {
	planned                       map[string]SessionID
	run, member, observed, resume string
	phase                         Phase
	reason                        Reason
}

func checkResumeHistory(t *testing.T, rows []resumeLogRow, want map[string]string) {
	t.Helper()
	dir := t.TempDir()
	teamInstance, _ := domainname.ParseInstanceName("core")
	project, _ := domainplace.NewProject(dir)
	file, err := os.Create(filepath.Join(dir, "core.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	enc := json.NewEncoder(file)
	for _, row := range rows {
		entry := map[string]any{
			"team": "core", "project": project.String(), "generation": row.run, "phase": row.phase,
		}
		if row.member != "" {
			entry["name"] = row.member
			entry["herdr"] = "core-" + row.member
			entry["kind"] = "codex"
		}
		if row.observed != "" {
			entry["reference"] = map[string]string{
				"source": "herdr:codex", "agent": "codex", "kind": "id", "value": row.observed,
			}
		}
		if row.resume != "" {
			entry["resume_reference"] = map[string]string{
				"agent": "codex", "kind": "id", "value": row.resume,
			}
		}
		if row.planned != nil {
			entry["planned_resume"] = row.planned
		}
		if row.reason != NoReason {
			entry["reason"] = ReasonCode(row.reason)
		}
		if err := enc.Encode(entry); err != nil {
			t.Fatal(err)
		}
	}

	history, err := At(dir).ResumeSessions(teamInstance, project)
	if err != nil {
		t.Fatal(err)
	}
	wantIDs := make(map[string]SessionID, len(want))
	for member, value := range want {
		id := SessionID{}
		if value != "" {
			id = SessionID{Agent: "codex", Kind: "id", Value: value}
		}
		wantIDs[member] = id
	}
	if !maps.Equal(history.Latest, wantIDs) {
		t.Fatalf("ResumeSessions.Latest = %+v; want %+v", history.Latest, wantIDs)
	}
}
