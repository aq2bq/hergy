package ops

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/ops/internal/herdr"
	"github.com/aq2bq/hergy/internal/ops/internal/protocol"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/sessionlog"
	"github.com/aq2bq/hergy/internal/ops/internal/team"
	"github.com/aq2bq/hergy/internal/ops/internal/turns"
	"github.com/aq2bq/hergy/internal/ops/teststate"
)

func TestTurnsRecordsSessionsAcrossStartChangesAndDisappearance(t *testing.T) {
	f := newTurnsFixture(t)
	store, err := runningstate.Open()
	if err != nil {
		t.Fatal(err)
	}
	teamName, project := fixtureDemoTeam(), projectPath(t.TempDir())
	generation, err := store.Begin(teamName, runningstate.Launch{Project: project})
	if err != nil {
		t.Fatal(err)
	}
	log, err := openSessionLog()
	if err != nil {
		t.Fatal(err)
	}
	r := &sessionlog.Recorder{
		Log: log, Now: f.w.clock, Report: func(err error) { t.Fatal(err) },
		Run: func() sessionlog.Run { return sessionlog.Run{Team: teamName, Generation: generation, Project: project} },
	}
	f.w.sessions = r
	const first = "11111111-2222-3333-4444-555555555555"
	const second = "22222222-2222-3333-4444-555555555555"
	const workerID = "33333333-2222-3333-4444-555555555555"
	live := func(name, pane, tab, id string) protocol.Agent {
		return protocol.AgentFrom(map[string]any{"name": name, "agent": "codex", "pane_id": pane,
			"tab_id": tab, "agent_status": "idle",
			"agent_session": map[string]any{"agent": "codex", "source": "fixture", "kind": "id", "value": id}})
	}
	tabs := []team.Tab{
		{ID: "t1", Label: fixtureSeen("demo"), Agents: fixtureSeenList([]string{"demo-lead"})},
		{ID: "tw", Label: fixtureSeen("worker:demo/helper"), Agents: fixtureSeenList([]string{"demo-helper"})},
	}
	agentsRead := true
	var duringRead func()
	f.w.read = func() ([]team.Tab, []protocol.Agent, bool, error) {
		if duringRead != nil {
			duringRead()
		}
		return tabs, f.agents, agentsRead, nil
	}
	rows := func(want int) []sessionlog.Record {
		t.Helper()
		got, err := log.Read(teamName)
		if err != nil || len(got) != want {
			t.Fatalf("history has %d rows, want %d: %+v, %v", len(got), want, got, err)
		}
		return got
	}
	member := definition.Start{Name: fixtureHerdrName("demo-lead"), Short: fixtureShortName("lead"), Kind: "codex"}
	worker := definition.Start{Name: fixtureHerdrName("demo-helper"), Short: fixtureShortName("helper"), Kind: "codex", From: fixtureMemberName("lead")}
	requested := f.now
	r.Starting(&member, "p1", requested)
	f.agents = []protocol.Agent{live("demo-lead", "p1", "t1", first)}
	f.later(time.Second)
	rows(1)
	duringRead = func() { r.Start(f.w.herdr, &member, "p1", requested, sessionlog.Undelivered) }
	f.later(time.Second)
	rows(2)
	duringRead = nil
	r.Starting(&worker, "p2", f.now)
	r.Start(f.w.herdr, &worker, "p2", f.now, sessionlog.Undelivered)
	f.agents = append(f.agents, live("demo-helper", "p2", "tw", workerID))
	f.later(time.Second)
	got := rows(6)
	if got[4].Phase != sessionlog.Observed || got[4].Worker || !got[5].Worker {
		t.Fatalf("observations assigned to the wrong attempts: %+v", got[4:])
	}
	f.later(time.Second)
	rows(6)
	f.agents[0] = live("demo-lead", "p1", "t1", second)
	f.later(time.Second)
	if id, _ := rows(7)[6].SessionID(); id.Value != second {
		t.Fatalf("changed reference not recorded: %+v", id)
	}
	f.agents = nil
	agentsRead = false
	f.later(time.Second)
	rows(7)
	agentsRead = true
	f.later(time.Second)
	goneAt := f.now
	for _, row := range rows(9)[7:] {
		if row.Phase != sessionlog.Gone || !row.At.Equal(goneAt) {
			t.Fatalf("missing disappearance time: %+v", row)
		}
	}
	f.later(time.Second)
	rows(9)
	if err := store.End(teamName); err != nil {
		t.Fatal(err)
	}
	codex := t.TempDir()
	t.Setenv("CODEX_HOME", codex)
	dir := filepath.Join(codex, "sessions")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{first, second, workerID} {
		const event = `{"type":"response_item","timestamp":"%s","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"fixture"}]}}`
		body := fmt.Sprintf("{\"type\":\"session_meta\",\"payload\":{\"id\":%q}}\n"+event+"\n"+event+"\n",
			id, goneAt.Format(time.RFC3339Nano), goneAt.Add(time.Nanosecond).Format(time.RFC3339Nano))
		if err := os.WriteFile(filepath.Join(dir, "rollout-fixture-"+id+".jsonl"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	transcript, err := ReadTranscript(t.Context(), TranscriptInput{Team: teamName})
	if err != nil || transcript.Incomplete() || len(transcript.Rows) != 3 || len(transcript.Sessions) != 3 {
		t.Fatalf("closed team did not retain its observed sessions: %+v, %v", transcript, err)
	}
	for _, session := range transcript.Sessions {
		if session.After != 1 {
			t.Fatalf("conversation was read past disappearance: %+v", session)
		}
	}
}

// turnsPort is a fake herdr for the watcher: the panes' text by herdr name,
// the prompts it was asked to send, and whether a prompt lands.
type turnsPort struct {
	panes   map[string]string
	reads   map[string]int // how many times each pane was read
	prompts []string       // "<target>\n<text>"
	stall   bool           // every prompt answers agent_prompt_stalled
}

func (p *turnsPort) Verify(string) error { return nil }

func (p *turnsPort) JSON(args ...string) (map[string]any, error) {
	if len(args) >= 4 && args[0] == "agent" && args[1] == "prompt" {
		if p.stall {
			_, err := protocol.Result(args, `{"error":{"code":"agent_prompt_stalled"}}`, "", 1)
			return nil, err
		}
		p.prompts = append(p.prompts, args[2]+"\n"+args[3])
		return map[string]any{}, nil
	}
	return nil, protocol.Failure(args, "", "unexpected: "+strings.Join(args, " "), 1)
}

func (p *turnsPort) Text(args ...string) (string, error) {
	if len(args) >= 3 && args[0] == "agent" && args[1] == "read" {
		if p.reads == nil {
			p.reads = map[string]int{}
		}
		p.reads[args[2]]++
		return p.panes[args[2]], nil
	}
	return "", protocol.Failure(args, "", "unexpected: "+strings.Join(args, " "), 1)
}

func humanNodeID() definition.NodeID { return definition.Human{}.ID() }
func memberNodeID(name string) definition.NodeID {
	return definition.NodeID{Kind: definition.KindMember, Name: name}
}

// starterGraph is hergy new's shape: human -> lead, lead -> builder,
// builder -> lead, lead -> human.
func starterGraph() *definition.Graph {
	e := func(a, b definition.NodeID) definition.Edge { return definition.Edge{From: a, To: b} }
	return definition.NewGraph([]definition.MemberNode{{Name: fixtureMemberName("lead")}, {Name: fixtureMemberName("builder")}}, nil, []definition.Edge{
		e(humanNodeID(), memberNodeID("lead")), e(memberNodeID("lead"), memberNodeID("builder")),
		e(memberNodeID("builder"), memberNodeID("lead")), e(memberNodeID("lead"), humanNodeID()),
	})
}

type turnsFixture struct {
	port   *turnsPort
	w      *turnWatcher
	out    *bytes.Buffer // the log: the sentences
	scr    *bytes.Buffer // the pane: the band
	agents []protocol.Agent
	now    time.Time
}

func newTurnsFixture(t *testing.T) *turnsFixture {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	inJapanese(t)
	f := &turnsFixture{port: &turnsPort{panes: map[string]string{}}, out: &bytes.Buffer{}, scr: &bytes.Buffer{}, now: time.Date(2026, 11, 6, 21, 20, 0, 0, time.UTC)}
	dir := t.TempDir()
	f.w = newTurnWatcher(fixtureDemoTeam(), starterGraph(), herdr.New(f.port), filepath.Join(dir, "demo.json"), f.out)
	f.w.screen = &screen{out: f.scr}
	f.w.band.width = func() int { return 120 }
	f.w.tells = turns.TellDir(dir, "demo")
	f.w.signals = turns.SignalDir(dir, "demo")
	f.w.read = func() ([]team.Tab, []protocol.Agent, bool, error) {
		tabs := []team.Tab{{ID: "t1", Label: fixtureSeen("demo"), Agents: fixtureSeenList([]string{"demo-lead", "demo-builder"})}}
		return tabs, f.agents, true, nil
	}
	f.w.clock = func() time.Time { return f.now }
	if err := f.w.load(); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *turnsFixture) set(name, status string, seq int) {
	for i := range f.agents {
		if f.agents[i].Name.String() == name {
			f.agents[i].Status, f.agents[i].Seq = status, seq
			return
		}
	}
	f.agents = append(f.agents, protocol.Agent{Name: fixtureSeen(name), Status: status, Seq: seq, TabID: "t1"})
}

// tell records a hergy tell the way the command does, from a member or the
// person ("").
func (f *turnsFixture) tell(t *testing.T, from, to string) {
	t.Helper()
	if err := turns.WriteTell(f.w.tells, turns.Tell{From: from, To: to, At: f.now}); err != nil {
		t.Fatal(err)
	}
}

// later moves the clock and ticks.
func (f *turnsFixture) later(d time.Duration) {
	f.now = f.now.Add(d)
	f.w.tick()
}

// TestTurnsRestsATurnThePersonOpened: nobody told builder anything; it works
// (the person typed) and stops with text. Nothing is sent, the human holds the
// turn, and the strip says the reply was the person's (d-b024, ac-6fe0).
func TestTurnsRestsATurnThePersonOpened(t *testing.T) {
	f := newTurnsFixture(t)
	f.set("demo-lead", "idle", 1)
	f.set("demo-builder", "idle", 1)
	f.port.panes["demo-builder"] = "⏺ 準備できています。\n❯ "
	f.w.tick()
	f.set("demo-builder", "working", 2)
	f.port.panes["demo-builder"] = ""
	f.later(time.Second)
	f.port.panes["demo-builder"] = "⏺ 準備できています。\n\n❯ 起動の文\n\n⏺ 起動しました。lead に要求を進めてほしい。\n❯ "
	f.set("demo-builder", "done", 3)
	f.later(time.Minute)
	if len(f.port.prompts) != 0 {
		t.Fatalf("prompts = %q, want none: the reply is the person's", f.port.prompts)
	}
	if f.w.state.Holder != turns.Human || f.w.state.From != "builder" || len(f.w.state.Asked) != 0 {
		t.Errorf("state = %+v, want the human holding it from builder, nothing asked", f.w.state)
	}
	if !strings.Contains(f.out.String(), "builder answered the human and stopped") {
		t.Errorf("the strip does not say the reply rested:\n%s", f.out.String())
	}
}

// TestTurnsDoesNotAskAMemberThatToldTheHuman: lead tells builder; builder
// writes for the person, runs hergy tell 人間 and stops. No question is sent,
// the strip says the turn went to the human, and nobody waits (d-e601, ac-bc44).
func TestTurnsDoesNotAskAMemberThatToldTheHuman(t *testing.T) {
	f := newTurnsFixture(t)
	f.set("demo-lead", "idle", 1)
	f.set("demo-builder", "idle", 1)
	f.port.panes["demo-builder"] = "⏺ 準備できています。\n❯ "
	f.w.tick()
	f.tell(t, "lead", "builder")
	f.later(time.Second)
	f.set("demo-builder", "working", 2)
	f.port.panes["demo-builder"] = ""
	f.later(time.Second)
	f.tell(t, "builder", turns.Human)
	f.later(time.Second)
	if !strings.Contains(f.out.String(), "builder -> the human: handed on with hergy tell") {
		t.Errorf("the strip does not note the tell to the human:\n%s", f.out.String())
	}
	f.port.panes["demo-builder"] = "⏺ 準備できています。\n\n❯ lead より: 報告して\n\n⏺ 人へ: 終わりました。\n❯ "
	f.set("demo-builder", "done", 3)
	f.later(time.Minute)
	if len(f.port.prompts) != 0 {
		t.Fatalf("prompts = %q, want none: builder said its text is the person's", f.port.prompts)
	}
	if f.w.state.Holder != turns.Human || f.w.state.From != "builder" || len(f.w.state.Asked) != 0 || len(f.w.state.Waits()) != 0 {
		t.Errorf("state = %+v, want the human holding it from builder, nothing asked, nobody waiting", f.w.state)
	}
	if !strings.Contains(f.out.String(), "builder -> the human: the turn went to the human") {
		t.Errorf("the strip does not say the turn went to the human:\n%s", f.out.String())
	}
}

// TestTurnsDrawsTheBandInItsPane: the pane gets the band, not the sentences:
// after lead's tell lands and builder works, the last draw names the members'
// states, the holder and who waits, and the handoff with its time; the
// sentences are in the log alone (r-4e04, ac-3d07).
func TestTurnsDrawsTheBandInItsPane(t *testing.T) {
	f := newTurnsFixture(t)
	f.set("demo-lead", "idle", 1)
	f.set("demo-builder", "idle", 1)
	f.port.panes["demo-builder"] = "⏺ 準備できています。\n❯ "
	f.w.tick()
	f.tell(t, "lead", "builder")
	f.later(time.Second)
	f.set("demo-builder", "working", 2)
	f.later(time.Second)
	draws := strings.Split(f.scr.String(), "\x1b[H")
	last := draws[len(draws)-1]
	for _, want := range []string{" demo  ", " lead ○ ", " builder \x1b[32m●\x1b[0m ", "turn: builder (from lead)", "waiting: lead → builder", "21:20:01 lead→builder →"} {
		if !strings.Contains(last, want) {
			t.Errorf("the band lacks %q:\n%q", want, last)
		}
	}
	if strings.Contains(f.scr.String(), "handed on with hergy tell") || !strings.Contains(f.out.String(), "lead -> builder: handed on with hergy tell") {
		t.Errorf("the sentence belongs in the log, not the pane:\npane %q\nlog %q", f.scr.String(), f.out.String())
	}
}

// TestTurnsAsksAnUnhandedTurnAndDeliversAsAnswered: lead tells builder;
// builder works, writes, stops without a tell. The watcher asks builder who
// it is for, naming lead as waiting; builder answers "lead"; the watcher
// delivers what builder wrote to lead, says it was as answered, and lead
// holds the turn from builder (d-80a5, ac-c928).
func TestTurnsAsksAnUnhandedTurnAndDeliversAsAnswered(t *testing.T) {
	f := newTurnsFixture(t)
	f.set("demo-lead", "idle", 1)
	f.set("demo-builder", "idle", 1)
	f.port.panes["demo-builder"] = "⏺ 準備できています。\n❯ "
	f.w.tick()
	f.tell(t, "lead", "builder")
	f.later(time.Second)
	if !strings.Contains(f.out.String(), "lead -> builder: handed on with hergy tell") {
		t.Errorf("the strip does not note the tell:\n%s", f.out.String())
	}
	f.set("demo-builder", "working", 2)
	f.port.panes["demo-builder"] = ""
	f.later(time.Second)
	if len(f.port.prompts) != 0 {
		t.Fatalf("the tell landing was acted on: %q", f.port.prompts)
	}
	f.port.panes["demo-builder"] = "⏺ 準備できています。\n\n❯ lead より: テストを書いて\n\n⏺ 書いています…\n\n⏺ テストを 3 件書いた。\n  すべて緑。\n\n✻ Worked for 20s\n❯ "
	f.set("demo-builder", "done", 3)
	f.later(time.Minute)
	if len(f.port.prompts) != 1 {
		t.Fatalf("prompts = %q, want the question to builder", f.port.prompts)
	}
	target, text, _ := strings.Cut(f.port.prompts[0], "\n")
	if target != "demo-builder" {
		t.Errorf("asked %q, want demo-builder", target)
	}
	for _, want := range []string{"hergy tell", "lead が答えを待っています。", "誰に渡しますか", "lead／人間／誰にも"} {
		if !strings.Contains(text, want) {
			t.Errorf("the question lacks %q:\n%s", want, text)
		}
	}
	if !strings.Contains(f.out.String(), "builder stopped without handing on. lead waits for the answer. Asking who it is for[herdr saw the stop]") {
		t.Errorf("the strip does not say builder is asked:\n%s", f.out.String())
	}
	if q, ok := f.w.state.Asked["builder"]; !ok || !strings.Contains(q.Text, "テストを 3 件書いた。") {
		t.Fatalf("state = %+v, want the question remembered with builder's text", f.w.state)
	}
	// The question lands; builder answers with one word.
	f.set("demo-builder", "working", 4)
	f.port.panes["demo-builder"] = ""
	f.later(time.Second)
	f.port.panes["demo-builder"] = "⏺ テストを 3 件書いた。\n  すべて緑。\n\n✻ Worked for 20s\n❯ hergy より: あなたは書いて止まりましたが…: lead／人間／誰にも\n\n⏺ lead\n❯ "
	f.set("demo-builder", "done", 5)
	f.later(time.Second)
	if len(f.port.prompts) != 2 {
		t.Fatalf("prompts = %q, want the delivery to lead", f.port.prompts)
	}
	target, text, _ = strings.Cut(f.port.prompts[1], "\n")
	if target != "demo-lead" {
		t.Errorf("delivered to %q, want demo-lead", target)
	}
	for _, want := range []string{"builder", "⏺ 書いています…\n\n⏺ テストを 3 件書いた。\n  すべて緑。", "herdr agent read demo-builder", "hergy tell"} {
		if !strings.Contains(text, want) {
			t.Errorf("the handoff lacks %q:\n%s", want, text)
		}
	}
	for _, bad := range []string{"準備できています", "Worked for", "❯", "誰に渡しますか"} {
		if strings.Contains(text, bad) {
			t.Errorf("the handoff carries %q, which builder did not write that turn:\n%s", bad, text)
		}
	}
	if !strings.Contains(f.out.String(), "builder -> lead: handed on (") || !strings.Contains(f.out.String(), "[as answered]") {
		t.Errorf("the strip does not say the delivery was as answered:\n%s", f.out.String())
	}
	if f.w.state.Holder != "lead" || f.w.state.From != "builder" || len(f.w.state.Asked) != 0 {
		t.Errorf("state = %+v, want lead holding it from builder", f.w.state)
	}
	saved, err := turns.Load(f.w.path, fixtureSeen("demo"))
	if err != nil || saved.Holder != "lead" || len(saved.Opened["lead"]) != 1 {
		t.Errorf("the saved state = %+v, %v; want lead holding it, opened by builder", saved, err)
	}
}

// TestTurnsLeavesAMemberThatToldAlone: lead tells builder; builder tells lead
// back during its turn and stops. Nothing is asked, nothing is sent: the tell
// did it (d-8b4e).
func TestTurnsLeavesAMemberThatToldAlone(t *testing.T) {
	f := newTurnsFixture(t)
	f.set("demo-lead", "idle", 1)
	f.set("demo-builder", "idle", 1)
	f.w.tick()
	f.tell(t, "lead", "builder")
	f.later(time.Second)
	f.set("demo-builder", "working", 2)
	f.later(time.Second)
	f.tell(t, "builder", "lead")
	f.later(time.Second)
	f.port.panes["demo-builder"] = "⏺ lead に渡した。\n❯ "
	f.set("demo-builder", "done", 3)
	f.later(time.Second)
	if len(f.port.prompts) != 0 || len(f.w.state.Asked) != 0 {
		t.Fatalf("prompts = %q, state = %+v; want nothing asked", f.port.prompts, f.w.state)
	}
	if f.w.state.Holder != "lead" || f.w.state.From != "builder" {
		t.Errorf("state = %+v, want lead holding it from builder", f.w.state)
	}
}

// TestTurnsAnswersThatNameNobodyOrNoOneLeaveTheTurnWithTheHuman.
func TestTurnsAnswersThatNameNobodyOrNoOneLeaveTheTurnWithTheHuman(t *testing.T) {
	for answer, want := range map[string]struct{ why, line string }{
		"誰にも":       {turns.WhyNobody, "builder answered nobody"},
		"lead か 人間": {turns.WhyUnclear, "builder's answer names no one party"},
	} {
		f := newTurnsFixture(t)
		f.w.state.Asked = map[string]turns.Question{"builder": {Seq: 3, At: f.now, Text: "結果", Candidates: []string{"lead"}, Waiting: []string{"lead"}}}
		f.set("demo-lead", "idle", 1)
		f.set("demo-builder", "working", 4)
		f.w.tick()
		f.port.panes["demo-builder"] = "⏺ " + answer + "\n❯ "
		f.set("demo-builder", "done", 5)
		f.later(time.Second)
		if len(f.port.prompts) != 0 || f.w.state.Holder != turns.Human || f.w.state.Why != want.why {
			t.Errorf("answer %q: prompts = %q, state = %+v", answer, f.port.prompts, f.w.state)
		}
		if !strings.Contains(f.out.String(), want.line) {
			t.Errorf("answer %q: the strip lacks %q:\n%s", answer, want.line, f.out.String())
		}
	}
}

// TestTurnsLeavesASilentUnaskableAndUndeliveredTurnWithTheHuman: a member
// that wrote nothing while lead waited is not asked; one that cannot be asked
// (the prompt never lands) and one whose answer's delivery never lands leave
// the turn with the human, with why.
func TestTurnsLeavesASilentUnaskableAndUndeliveredTurnWithTheHuman(t *testing.T) {
	f := newTurnsFixture(t)
	f.set("demo-lead", "idle", 1)
	f.set("demo-builder", "idle", 1)
	f.port.panes["demo-builder"] = "⏺ 前の文\n❯ "
	f.w.tick()
	f.tell(t, "lead", "builder")
	f.set("demo-builder", "working", 2)
	f.later(time.Second)
	f.set("demo-builder", "idle", 3)
	f.later(time.Second)
	if len(f.port.prompts) != 0 || f.w.state.Holder != turns.Human || f.w.state.Why != turns.WhySilent {
		t.Fatalf("a silent stop: prompts = %q, state = %+v", f.port.prompts, f.w.state)
	}
	if !strings.Contains(f.out.String(), "builder stopped without writing a line; lead waits for the answer.") {
		t.Errorf("the strip does not name lead as waiting:\n%s", f.out.String())
	}
	// Asked, but the question never lands.
	f.port.stall = true
	f.tell(t, "lead", "builder")
	f.set("demo-builder", "working", 4)
	f.later(time.Second)
	f.port.panes["demo-builder"] = "⏺ 前の文\n\n⏺ 書いた\n❯ "
	f.set("demo-builder", "done", 5)
	f.later(time.Second)
	if f.w.state.Holder != turns.Human || f.w.state.Why != turns.WhyUnanswered || len(f.w.state.Asked) != 0 {
		t.Errorf("an unaskable member: state = %+v, want the human holding it", f.w.state)
	}
	if !strings.Contains(f.out.String(), "builder could not be asked (") || !strings.Contains(f.out.String(), "agent_prompt_stalled") {
		t.Errorf("the strip does not say why:\n%s", f.out.String())
	}
	// Answered "lead", but the delivery never lands.
	f.port.stall = false
	f.tell(t, "lead", "builder")
	f.set("demo-builder", "working", 6)
	f.later(time.Second)
	f.port.panes["demo-builder"] = "⏺ 書いた\n\n⏺ また書いた\n❯ "
	f.set("demo-builder", "done", 7)
	f.later(time.Second)
	if len(f.w.state.Asked) != 1 {
		t.Fatalf("state = %+v, want builder asked", f.w.state)
	}
	f.port.stall = true
	f.set("demo-builder", "working", 8)
	f.later(time.Second)
	f.port.panes["demo-builder"] = "⏺ また書いた\n\n⏺ lead\n❯ "
	f.set("demo-builder", "done", 9)
	f.later(time.Second)
	if f.w.state.Holder != turns.Human || f.w.state.Why != turns.WhyUndelivered {
		t.Errorf("an undelivered answer: state = %+v, want the human holding it", f.w.state)
	}
}

// TestTurnsSeesThePersonStartATurn: a member that goes working without a tell
// or a delivery was started by the person; the watcher notes it and holds
// nothing against it.
func TestTurnsSeesThePersonStartATurn(t *testing.T) {
	f := newTurnsFixture(t)
	f.set("demo-lead", "idle", 1)
	f.w.tick()
	f.set("demo-lead", "working", 2)
	f.w.tick()
	if f.w.state.Holder != "lead" || f.w.state.From != turns.Human {
		t.Errorf("state = %+v, want lead holding it from the human", f.w.state)
	}
	if !strings.Contains(f.out.String(), "the human started lead's turn") {
		t.Errorf("the watcher's pane says nothing:\n%s", f.out.String())
	}
}

// TestTurnsActsOnTheSignalBeforeHerdrSeesTheStop: builder's harness says the
// turn ended while herdr still says working; the watcher asks builder at once
// with the signal's text, says it came as a signal, and the stop herdr then
// sees acts on nothing again (r-378e, d-ef1d, d-5f1a).
func TestTurnsActsOnTheSignalBeforeHerdrSeesTheStop(t *testing.T) {
	f := newTurnsFixture(t)
	f.w.wired["builder"] = true
	f.set("demo-lead", "idle", 1)
	f.set("demo-builder", "idle", 1)
	f.w.tick()
	f.tell(t, "lead", "builder")
	f.set("demo-builder", "working", 2)
	f.later(time.Second)
	if err := turns.WriteSignal(f.w.signals, turns.Signal{Member: "builder", At: f.now, Text: "テストを 3 件書いた。\nすべて緑。", Source: "claude"}); err != nil {
		t.Fatal(err)
	}
	f.later(time.Second)
	if len(f.port.prompts) != 1 || !strings.HasPrefix(f.port.prompts[0], "demo-builder\n") {
		t.Fatalf("prompts = %q, want the question to builder from the signal", f.port.prompts)
	}
	if f.w.state.Asked["builder"].Text != "テストを 3 件書いた。\nすべて緑。" {
		t.Errorf("state = %+v, want the signal's text waiting", f.w.state)
	}
	if !strings.Contains(f.out.String(), "Asking who it is for[signal: claude]") {
		t.Errorf("the strip does not say the signal ended it:\n%s", f.out.String())
	}
	// herdr sees the stop a second later: the pane is not read, nothing more is sent.
	f.port.panes["demo-builder"] = "⏺ ペインには別の文字\n❯ "
	f.set("demo-builder", "done", 3)
	f.later(time.Second)
	if len(f.port.prompts) != 1 {
		t.Errorf("the stop the signal ended was acted on again: %q", f.port.prompts)
	}
	if f.w.state.Handed["builder"] != 3 {
		t.Errorf("state = %+v, want builder's stop 3 marked", f.w.state)
	}
}

// TestTurnsWaitsForAWiredMembersSignalThenReadsThePane: a wired member's stop
// is not acted on from the pane at once; with no signal in SignalGrace the pane
// is read and the line says so.
func TestTurnsWaitsForAWiredMembersSignalThenReadsThePane(t *testing.T) {
	f := newTurnsFixture(t)
	f.w.wired["builder"] = true
	f.set("demo-lead", "idle", 1)
	f.set("demo-builder", "idle", 1)
	f.port.panes["demo-builder"] = "❯ "
	f.w.tick()
	f.tell(t, "lead", "builder")
	f.set("demo-builder", "working", 2)
	f.port.panes["demo-builder"] = ""
	f.later(time.Second)
	f.port.panes["demo-builder"] = "⏺ ペインから読んだ本文\n❯ "
	f.set("demo-builder", "done", 3)
	f.later(time.Second)
	if len(f.port.prompts) != 0 {
		t.Fatalf("a wired member's stop was acted on before its signal could come: %q", f.port.prompts)
	}
	f.later(turns.SignalGrace)
	if len(f.port.prompts) != 1 || !strings.Contains(f.w.state.Asked["builder"].Text, "ペインから読んだ本文") {
		t.Fatalf("prompts = %q, state = %+v; want builder asked with the pane's text after the grace", f.port.prompts, f.w.state)
	}
	if !strings.Contains(f.out.String(), "[no signal within 5 seconds; herdr saw the stop]") {
		t.Errorf("the watcher's pane does not say the signal never came:\n%s", f.out.String())
	}
}

// An orphaned legacy recipient cannot be made into a model name. It follows
// the normal missing-agent outcomes without inventing an observed target.
func TestWatcherTreatsAnInvalidOrphanAsAnAbsentRecipient(t *testing.T) {
	for _, operation := range []string{"ask", "deliver"} {
		t.Run(operation, func(t *testing.T) {
			f := newTurnsFixture(t)
			f.w.state.Holder = "1"
			if operation == "ask" {
				f.w.state.Asked = map[string]turns.Question{"1": {At: f.now}}
			}
			calls := &orphanPort{Port: f.port}
			f.w.herdr = herdr.New(calls)
			action := turns.Action{To: "1", From: "lead"}
			if operation == "ask" {
				f.w.ask(action, "")
			} else {
				f.w.deliver(action, "")
			}
			if calls.calls != 0 {
				t.Fatalf("contacted herdr %d times", calls.calls)
			}
			if f.w.state.Holder != turns.Human {
				t.Fatalf("holder=%q", f.w.state.Holder)
			}
			if _, asked := f.w.state.Asked["1"]; asked {
				t.Fatal("left the missing recipient asked")
			}
		})
	}
}

type orphanPort struct {
	herdr.Port
	calls int
}

func (p *orphanPort) JSON(args ...string) (map[string]any, error) {
	p.calls++
	return p.Port.JSON(args...)
}
func (p *orphanPort) Text(args ...string) (string, error) { p.calls++; return p.Port.Text(args...) }

// TestTurnsDoesNotReadAWiredMembersPaneEachTurn: herdr scrolls an agent's pane
// to read its scrollback, so a pane read at every stop is a pane that moves
// under the person reading it. A wired member's text comes with its signal:
// its pane is not read while the signals come. A member that is not wired is
// still read at each stop, for the part it wrote since (ac-73f0).
func TestTurnsDoesNotReadAWiredMembersPaneEachTurn(t *testing.T) {
	f := newTurnsFixture(t)
	f.w.wired["builder"] = true
	f.set("demo-lead", "idle", 1)
	f.set("demo-builder", "idle", 1)
	f.w.tick()
	seq := 1
	for range 3 {
		f.tell(t, "lead", "builder")
		seq++
		f.set("demo-builder", "working", seq)
		f.set("demo-lead", "working", seq)
		f.later(time.Second)
		if err := turns.WriteSignal(f.w.signals, turns.Signal{Member: "builder", At: f.now, Text: "done", Source: "claude"}); err != nil {
			t.Fatal(err)
		}
		f.later(time.Second)
		seq++
		f.set("demo-builder", "done", seq)
		f.set("demo-lead", "idle", seq)
		f.later(time.Second)
		f.later(turns.SignalGrace)
	}
	if got := f.port.reads["demo-builder"]; got != 0 {
		t.Errorf("the wired member's pane was read %d times over 3 turns, want 0", got)
	}
	if got := f.port.reads["demo-lead"]; got < 3 {
		t.Errorf("the member with no signal was read %d times over 3 stops, want one read a stop", got)
	}
}

func TestTurnsRecognizesAWorkerHiredAfterWatchingBegan(t *testing.T) {
	f := newTurnsFixture(t)
	if err := teststate.Write(teststate.Team{Name: "demo", Definition: "demo", Project: t.TempDir(), StartedAt: f.now}); err != nil {
		t.Fatal(err)
	}
	f.set("demo-lead", "idle", 1)
	f.w.tick() // The watcher is already running before the hire.
	store, err := runningstate.Open()
	if err != nil {
		t.Fatal(err)
	}
	state, exists, err := store.Read(fixtureDemoTeam())
	if err != nil || !exists {
		t.Fatalf("state: %t %v", exists, err)
	}
	if err := store.Hire(fixtureDemoTeam(), state.Generation(), runningstate.Worker{Name: "demo-scroll", From: "lead", Tab: "worker:demo/scroll", Time: f.now}); err != nil {
		t.Fatal(err)
	}
	f.w.read = func() ([]team.Tab, []protocol.Agent, bool, error) {
		return []team.Tab{
			{ID: "t1", Label: fixtureSeen("demo"), Agents: fixtureSeenList([]string{"demo-lead"})},
			{ID: "tw", Label: fixtureSeen("worker:demo/scroll"), Agents: fixtureSeenList([]string{"demo-scroll"})},
		}, f.agents, true, nil
	}
	f.set("demo-scroll", "working", 2)
	f.later(time.Second)
	f.port.panes["demo-scroll"] = "finished the task"
	f.set("demo-scroll", "done", 3)
	f.later(time.Second)
	question, asked := f.w.state.Asked["scroll"]
	if !asked || len(question.Waiting) != 1 || question.Waiting[0] != "lead" {
		t.Fatalf("worker's first turn: asked=%t question=%+v; want its hirer lead waiting", asked, question)
	}
	if len(f.port.prompts) != 1 || !strings.HasPrefix(f.port.prompts[0], "demo-scroll\n") {
		t.Fatalf("prompts=%q", f.port.prompts)
	}
	f.set("demo-scroll", "working", 4)
	f.later(time.Second)
	f.port.panes["demo-scroll"] = "lead"
	f.set("demo-scroll", "done", 5)
	f.later(time.Second)
	if len(f.port.prompts) != 2 || !strings.HasPrefix(f.port.prompts[1], "demo-lead\n") || !strings.Contains(f.port.prompts[1], "finished the task") {
		t.Fatalf("worker result was not handed to its hirer: %q", f.port.prompts)
	}
}
