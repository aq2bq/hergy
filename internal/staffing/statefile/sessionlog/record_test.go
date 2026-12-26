package sessionlog

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"github.com/aq2bq/hergy/internal/staffing/statefile"
)

type sessionPort struct {
	name     domainname.Seen
	pane, id string
	err      error
	gets     int
}

func (p *sessionPort) Lookup(target domainname.Target) (rexadapter.Agent, error) {
	return p.RetainedSession(target)
}

func (p *sessionPort) RetainedSession(domainname.Target) (rexadapter.Agent, error) {
	p.gets++
	if p.err != nil {
		return rexadapter.Agent{}, p.err
	}
	return rexadapter.Agent{Name: p.name, PaneID: domainname.PaneID(p.pane), Kind: agentkind.FromProfile("codex"), Session: rexadapter.ObserveSession("rex-turn-done", "codex", "id", p.id)}, nil
}

func TestWorkerObservationsSurviveTeamEnd(t *testing.T) {
	dir := t.TempDir()
	store := statefile.At(filepath.Join(dir, "teams"))
	teamInstance, _ := domainname.ParseInstanceName("demo")
	project, _ := domainplace.NewProject(dir)
	gen, err := store.Begin(teamInstance, statefile.LaunchInputs{Project: project, Workspace: statefile.Workspace{ID: "session:01a27827-3a32-7de2-8311-7bab3356b0bd"}})
	if err != nil {
		t.Fatal(err)
	}
	requested := time.Date(2026, 12, 8, 11, 0, 0, 123456789, time.FixedZone("JST", 9*60*60))
	now := requested.Add(time.Second)
	r := Recorder{
		Log: At(filepath.Join(dir, "sessions")),
		Run: func() Run { return Run{teamInstance, gen, project} },
		Now: func() time.Time { return now }, Report: func(err error) { t.Fatal(err) },
	}
	from, _ := domainname.ParseMemberName("lead")
	short, _ := domainname.ParseWorkerName("reader")
	target, err := domainname.RunningNames(teamInstance.Ref()).WorkerTarget(short)
	if err != nil {
		t.Fatal(err)
	}
	port := &sessionPort{name: target.Observation(), pane: "w1:p2"}
	h := port
	worker := staffing.MemberStart{Name: target, Short: short.Short(), From: from, Kind: agentkind.FromProfile("codex")}
	r.Begin()
	r.Start(h, &worker, "w1:p2", requested, NoReason)
	if r.BeforeClose(h, target.Observation(), "w2:p2", true) != nil || port.gets != 1 {
		t.Fatal("a pane outside the recorded launch was observed")
	}
	now = now.Add(time.Second)
	port.id = "fixture-session"
	if r.BeforeClose(h, target.Observation(), "w1:p2", true) == nil {
		t.Fatal("worker's late session was missed")
	}
	if err := store.End(teamInstance); err != nil {
		t.Fatal(err)
	}
	rows, err := r.Log.Read(teamInstance)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0].Phase != Began || rows[1].Reason != Missing || rows[2].Phase != Closing {
		t.Fatalf("wrong history: %+v", rows)
	}
	last := rows[2]
	if last.Reference == nil || last.Reference.Value != "fixture-session" || last.Name != "reader" || !last.Worker || last.Generation != gen.String() {
		t.Fatalf("wrong worker session: %+v", last)
	}
	if last.RequestedAt == nil || last.RequestedAt.Format(time.RFC3339Nano) != requested.Format(time.RFC3339Nano) || !last.At.Equal(now) {
		t.Fatalf("closing lost the requested or observed time: %+v", last)
	}
}

func TestMissingOrChangedReferenceIsRecordedAtClose(t *testing.T) {
	dir := t.TempDir()
	teamInstance, _ := domainname.ParseInstanceName("demo")
	project, _ := domainplace.NewProject(dir)
	gen, err := statefile.At(filepath.Join(dir, "teams")).Begin(teamInstance, statefile.LaunchInputs{Project: project, Workspace: statefile.Workspace{ID: "session:01a27827-3a32-7de2-8311-7bab3356b0bd"}})
	if err != nil {
		t.Fatal(err)
	}
	short, _ := domainname.ParseMemberName("lead")
	target, _ := domainname.RunningNames(teamInstance.Ref()).MemberTarget(short)
	start := staffing.MemberStart{Name: target, Short: short.Short(), Kind: agentkind.FromProfile("codex")}
	r := Recorder{Log: At(dir), Run: func() Run { return Run{teamInstance, gen, project} },
		Now: func() time.Time { return time.Unix(10, 0) }, Report: func(err error) { t.Fatal(err) }}
	port := &sessionPort{name: target.Observation(), pane: "w1:p1", id: "first"}
	h := port
	r.Start(h, &start, "w1:p1", time.Unix(1, 0), NoReason)
	port.id = "second"
	cancel := r.BeforeClose(h, target.Observation(), "w1:p1", false)
	if cancel == nil {
		t.Fatal("closing observation missing")
	}
	cancel()
	port.err = &rexadapter.Failure{Kind: rexadapter.Gone}
	if r.BeforeClose(h, target.Observation(), "w1:p1", false) == nil {
		t.Fatal("missing session at close was dropped")
	}
	rows, err := r.Log.Read(teamInstance)
	if err != nil {
		t.Fatal(err)
	}
	var phases []Phase
	for _, row := range rows {
		phases = append(phases, row.Phase)
	}
	if !slices.Equal(phases, []Phase{Started, Closing, CloseFailed, Closing}) {
		t.Fatalf("wrong observations: %+v", rows)
	}
	if rows[0].Reference.Value != "first" || rows[1].Reference.Value != "second" || rows[3].Reason != AgentGone || rows[3].Reference != nil {
		t.Fatalf("wrong references and failures: %+v", rows)
	}
}

func TestReadObservationWithoutRequestedTime(t *testing.T) {
	dir := t.TempDir()
	teamInstance, _ := domainname.ParseInstanceName("demo")
	data := `{"team":"demo","generation":"first","phase":"started","at":"2026-12-08T11:00:00+09:00","future_field":true}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "demo.jsonl"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	rows, err := At(dir).Read(teamInstance)
	if err != nil || len(rows) != 1 || rows[0].RequestedAt != nil {
		t.Fatalf("could not read older record: %+v, %v", rows, err)
	}
}

func TestReplyConversationUsesTheLiveIDOrTheSamePanesResume(t *testing.T) {
	teamInstance, _ := domainname.ParseInstanceName("fixture")
	run := Run{Instance: teamInstance, Generation: "launch"}
	recorder := Recorder{
		Log: At(t.TempDir()), Run: func() Run { return run },
		Now: time.Now, Report: func(err error) { t.Fatal(err) },
	}
	const label = "fixture-recipient"
	recorder.save(run, Record{
		Phase: Started, Agent: label, Pane: "pane-1", Kind: "agy", Worker: true,
		ResumeReference: &SessionID{Agent: "agy", Kind: "id", Value: "selected"},
	})
	agent := rexadapter.Agent{Name: domainname.Observe(label), PaneID: "pane-1", Kind: agentkind.FromProfile("agy")}
	for _, tc := range []struct {
		name      string
		kind, ref string
		id        string
		worker    bool
		pane      domainname.PaneID
		want      staffing.ConversationRef
	}{
		{"current report", "agy", "id", "reported", true, "pane-1", "reported"},
		{"other kind", "codex", "id", "other", true, "pane-1", "selected"},
		{"title", "agy", "title", "window", true, "pane-1", "selected"},
		{"empty id", "agy", "id", "", true, "pane-1", "selected"},
		{"different pane", "agy", "title", "window", true, "pane-2", ""},
		{"different participation", "agy", "title", "window", false, "pane-1", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			agent.PaneID = tc.pane
			agent.Session = rexadapter.ObserveSession("rex", tc.kind, tc.ref, tc.id)
			if got := recorder.ReplyConversation(agent, tc.worker); got != tc.want {
				t.Fatalf("reply conversation = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestReplyConversationDoesNotReadHistoryWhenRexHasAnID(t *testing.T) {
	recorder := Recorder{Run: func() Run {
		t.Fatal("resolved Rex observation read launch history")
		return Run{}
	}}
	agent := rexadapter.Agent{
		Kind:    agentkind.FromProfile("agy"),
		Session: rexadapter.ObserveSession("rex", "agy", "id", "reported"),
	}
	if got := recorder.ReplyConversation(agent, false); got != "reported" {
		t.Fatalf("reply conversation = %q, want reported", got)
	}
}

func TestReplyConversationWithoutHistoryUsesTheRexValue(t *testing.T) {
	var recorder *Recorder
	agent := rexadapter.Agent{
		Kind:    agentkind.FromProfile("agy"),
		Session: rexadapter.ObserveSession("rex", "agy", "title", "window"),
	}
	if got := recorder.ReplyConversation(agent, false); got != "window" {
		t.Fatalf("reply conversation = %q, want window", got)
	}
}
