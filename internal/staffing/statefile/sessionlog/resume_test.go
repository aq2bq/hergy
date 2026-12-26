package sessionlog

import (
	"maps"
	"testing"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
)

func TestLatestMemberSessions(t *testing.T) {
	log := At(t.TempDir())
	project, _ := domainplace.NewProject(t.TempDir())
	other, _ := domainplace.NewProject(t.TempDir())
	teamInstance, _ := domainname.ParseInstanceName("core")
	record := func(project domainplace.Project, run, name string, phase Phase, pane domainname.PaneID, worker bool, id string) {
		t.Helper()
		row := Record{Instance: teamInstance.String(), Project: project.String(), Generation: run, Phase: phase, Agent: name, Pane: pane, Kind: "codex", Worker: worker}
		if id != "" {
			row.Reference = &reference{Source: "integration", Agent: "codex", Kind: "session_id", Value: id}
		}
		if err := log.append(teamInstance, row); err != nil {
			t.Fatal(err)
		}
	}
	record(project, "old", "core-old", Started, "%0", false, "old-session")
	record(project, "latest", "core-lead", Started, "%1", false, "initial")
	record(project, "latest", "core-lead", Observed, "%1", false, "observed")
	record(project, "latest", "core-lead", Closing, "%1", false, "closing")
	record(project, "latest", "core-lead", Started, "%2", false, "")
	record(project, "latest", "core-lead", Observed, "%1", false, "stale-pane")
	record(project, "latest", "core-builder", Started, "%3", false, "")
	record(project, "latest", "core-verifier", Starting, "%4", false, "")
	record(project, "latest", "core-builder", Started, "%5", true, "worker-with-same-name")
	record(project, "latest", "core-worker", Started, "%6", true, "worker")
	record(project, "old", "core-old", Observed, "%0", false, "late-old-observation")
	record(other, "elsewhere", "core-lead", Started, "%7", false, "different-project")

	history, err := log.ResumeSessions(teamInstance, project)
	want := map[string]SessionID{
		"core-lead":     {Agent: "codex", Kind: "session_id", Value: "closing"},
		"core-builder":  {},
		"core-verifier": {},
	}
	if err != nil || !maps.Equal(history.Latest, want) {
		t.Fatalf("ResumeSessions.Latest = %v, %v; want %v", history.Latest, err, want)
	}

	record(project, "empty", "", Began, "", false, "")
	history, err = log.ResumeSessions(teamInstance, project)
	if err != nil || len(history.Latest) != 0 {
		t.Fatalf("ResumeSessions.Latest after an empty run = %v, %v; want no sessions", history.Latest, err)
	}
}
