package launcher

import (
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/definition"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/ops/internal/herdr"
	"github.com/aq2bq/hergy/internal/ops/internal/protocol"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/sessionlog"
)

type sessionPort struct {
	*fakePort
	id      string
	onStart func()
}

func (p *sessionPort) JSON(args ...string) (map[string]any, error) {
	if len(args) >= 2 && args[0] == "agent" && args[1] == "start" {
		p.onStart()
	}
	result, err := p.fakePort.JSON(args...)
	if err == nil && slices.Equal(args, []string{"agent", "get", "p1"}) {
		result["agent"].(map[string]any)["agent_session"] = map[string]any{
			"source": "herdr:codex", "agent": "codex", "kind": "id", "value": p.id,
		}
	}
	return result, err
}

func TestSessionReadFollowsReceiptAndPrecedesClose(t *testing.T) {
	dir := t.TempDir()
	project := projectPath(dir)
	team, _ := domainname.ParseTeamName("team")
	generation, err := runningstate.At(filepath.Join(dir, "teams")).Begin(team, runningstate.Launch{Project: project})
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Date(2026, 12, 8, 11, 0, 0, 123456789, time.FixedZone("JST", 9*60*60))
	port := &sessionPort{fakePort: &fakePort{agents: map[string]protocol.Agent{}}, id: "first"}
	member := definition.Start{Name: fixtureHerdrName("team-a"), Short: fixtureShortName("a"), Kind: "codex", Prompt: "a fixture message"}
	recorder := &sessionlog.Recorder{Log: sessionlog.At(filepath.Join(dir, "sessions")),
		Run: func() sessionlog.Run { return sessionlog.Run{Team: team, Generation: generation, Project: project} },
		Now: func() time.Time { return clock }, Report: func(err error) { t.Fatal(err) }}
	port.onStart = func() {
		rows, err := recorder.Log.Read(team)
		if err != nil || len(rows) != 1 || rows[0].Phase != sessionlog.Starting || !rows[0].RequestedAt.Equal(clock) {
			t.Fatalf("start request was not recorded before calling Herdr: %+v, %v", rows, err)
		}
	}
	l := New([]definition.Start{member}, team.Observation(), project, herdr.New(port), 1000, io.Discard).WithSessions(recorder)
	l.place(member.Name.String(), "p1")
	if err := l.start(&member, NextRefresh(), ""); err != nil {
		t.Fatal(err)
	}
	target := downTarget{name: member.Name.Observation(), pane: "p1"}
	if err := l.closePane(target, true); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(time.Second)
	port.id = "second"
	if err := l.closePane(target, false); err != nil {
		t.Fatal(err)
	}
	var captures []string
	for _, call := range port.calls {
		if strings.HasPrefix(call, "agent read") || call == "agent get p1" || call == "pane close p1" {
			captures = append(captures, call)
		}
	}
	want := []string{"agent read team-a --source visible", "agent read team-a --source visible", "agent get p1", "agent get p1", "pane close p1"}
	if !slices.Equal(captures, want) {
		t.Fatalf("observations outside their operation boundaries: %v", captures)
	}
	rows, err := recorder.Log.Read(team)
	if err != nil || len(rows) != 3 {
		t.Fatalf("history = %+v, %v", rows, err)
	}
	if rows[1].Reference.Value != "first" || rows[2].Reference.Value != "second" || !rows[2].At.Equal(clock) || !rows[2].RequestedAt.Equal(clock.Add(-time.Second)) {
		t.Fatalf("missing start or closing evidence: %+v", rows)
	}
}
