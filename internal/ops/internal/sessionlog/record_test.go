package sessionlog

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/definition"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/ops/internal/herdr"
	"github.com/aq2bq/hergy/internal/ops/internal/name"
	"github.com/aq2bq/hergy/internal/ops/internal/protocol"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
)

type sessionPort struct {
	name, pane, id, integration string
	err                         error
	gets                        int
}

func (p *sessionPort) Verify(string) error { return nil }

func (p *sessionPort) JSON(_ ...string) (map[string]any, error) {
	p.gets++
	if p.err != nil {
		return nil, p.err
	}
	return map[string]any{"agent": map[string]any{"name": p.name, "pane_id": p.pane, "agent": "codex",
		"agent_session": map[string]any{"source": "herdr:codex", "agent": "codex", "kind": "id", "value": p.id}}}, nil
}

func (p *sessionPort) Text(args ...string) (string, error) {
	switch {
	case slices.Equal(args, []string{"integration", "status"}):
		return p.integration, nil
	case slices.Equal(args, []string{"integration", "status", "--outdated-only"}):
		return "installed herdr integrations need updating; run herdr integration install codex and herdr integration install opencode.\n", nil
	default:
		return "", nil
	}
}

func TestWorkerObservationsSurviveTeamEnd(t *testing.T) {
	dir := t.TempDir()
	store := runningstate.At(filepath.Join(dir, "teams"))
	team, _ := domainname.ParseTeamName("demo")
	project, _ := domainplace.NewProject(dir)
	gen, err := store.Begin(team, runningstate.Launch{Project: project})
	if err != nil {
		t.Fatal(err)
	}
	requested := time.Date(2026, 12, 8, 11, 0, 0, 123456789, time.FixedZone("JST", 9*60*60))
	now := requested.Add(time.Second)
	r := Recorder{
		Log: At(filepath.Join(dir, "sessions")),
		Run: func() Run { return Run{team, gen, project} },
		Now: func() time.Time { return now }, Report: func(err error) { t.Fatal(err) },
	}
	from, _ := domainname.ParseMemberName("lead")
	short, _ := domainname.ParseWorkerName("reader")
	target, err := domainname.RunningNames(team.Ref()).WorkerTarget(short)
	if err != nil {
		t.Fatal(err)
	}
	port := &sessionPort{name: target.String(), pane: "w1:p2", integration: `pi: not installed (/hooks/pi)
codex: outdated (v8 < v10) (/hooks/codex)
opencode: outdated (v12 < v13) (/hooks/opencode)
`}
	h := herdr.New(port)
	worker := definition.Start{Name: target, Short: short.Short(), From: from, Kind: "codex"}
	r.Begin()
	r.Start(h, &worker, "w1:p2", requested, "")
	if r.BeforeClose(h, name.Observe(target.String()), "w2:p2", true) != nil || port.gets != 1 {
		t.Fatal("a pane outside the recorded launch was observed")
	}
	now = now.Add(time.Second)
	port.id = "fixture-session"
	if r.BeforeClose(h, name.Observe(target.String()), "w1:p2", true) == nil {
		t.Fatal("worker's late session was missed")
	}
	if err := store.End(team); err != nil {
		t.Fatal(err)
	}
	rows, err := r.Log.Read(team)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0].Phase != Began || rows[1].Reason != Outdated || rows[2].Phase != Closing {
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
	team, _ := domainname.ParseTeamName("demo")
	project, _ := domainplace.NewProject(dir)
	gen, err := runningstate.At(filepath.Join(dir, "teams")).Begin(team, runningstate.Launch{Project: project})
	if err != nil {
		t.Fatal(err)
	}
	short, _ := domainname.ParseMemberName("lead")
	target, _ := domainname.RunningNames(team.Ref()).MemberTarget(short)
	start := definition.Start{Name: target, Short: short.Short(), Kind: "codex"}
	r := Recorder{Log: At(dir), Run: func() Run { return Run{team, gen, project} },
		Now: func() time.Time { return time.Unix(10, 0) }, Report: func(err error) { t.Fatal(err) }}
	port := &sessionPort{name: target.String(), pane: "w1:p1", id: "first"}
	h := herdr.New(port)
	r.Start(h, &start, "w1:p1", time.Unix(1, 0), "")
	port.id = "second"
	cancel := r.BeforeClose(h, name.Observe(target.String()), "w1:p1", false)
	if cancel == nil {
		t.Fatal("closing observation missing")
	}
	cancel()
	_, port.err = protocol.Result(nil, `{"error":{"code":"agent_not_found"}}`, "", 1)
	if r.BeforeClose(h, name.Observe(target.String()), "w1:p1", false) == nil {
		t.Fatal("missing session at close was dropped")
	}
	rows, err := r.Log.Read(team)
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
	team, _ := domainname.ParseTeamName("demo")
	data := `{"team":"demo","generation":"first","phase":"started","at":"2026-12-08T11:00:00+09:00","future_field":true}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "demo.jsonl"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	rows, err := At(dir).Read(team)
	if err != nil || len(rows) != 1 || rows[0].RequestedAt != nil {
		t.Fatalf("could not read older record: %+v, %v", rows, err)
	}
}
