package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/staffing/statefile/sessionlog"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

type reportedTurnPrompt struct{ asks int }

func (p *reportedTurnPrompt) PromptWait(domainname.Target, i18n.AgentText, int) error {
	p.asks++
	return nil
}

func (p *reportedTurnPrompt) ConfirmPrompt(domainname.Target, i18n.AgentText) error { return nil }

type reportedTurnSession struct{ agent staffingrex.Agent }

func (s reportedTurnSession) Lookup(domainname.Target) (staffingrex.Agent, error) {
	return s.agent, nil
}

func (s reportedTurnSession) RetainedSession(domainname.Target) (staffingrex.Agent, error) {
	return s.agent, nil
}

func TestReportedDoneClosesAnAgyTurnAfterTheSignalGrace(t *testing.T) {
	for _, tc := range []struct {
		name, kind, before, after, hook, reply string
		resumed                                bool
		wantReason                             turntaking.OutsideReason
		wantReply                              string
	}{
		{name: "missing hook", kind: "agy", before: "working", after: "done", wantReason: turntaking.Silent},
		{name: "native transcript", kind: "agy", before: "working", after: "done", reply: "native reply", wantReply: "native reply"},
		{name: "requested resume", kind: "agy", before: "working", after: "done", reply: "resumed reply", wantReply: "resumed reply", resumed: true},
		{name: "early hook wins", kind: "agy", before: "working", after: "done", hook: "early", reply: "native reply", wantReply: "hook reply"},
		{name: "late hook replaces the inferred end", kind: "agy", before: "working", after: "done", hook: "late", reply: "native reply", wantReply: "hook reply"},
		{name: "old done after tell", kind: "agy", before: "done", after: "done", wantReason: turntaking.EndUnconfirmed},
		{name: "idle after escape", kind: "agy", before: "working", after: "idle", wantReason: turntaking.EndUnconfirmed},
		{name: "blocked", kind: "agy", before: "working", after: "blocked"},
		{name: "claude still waits for hook", kind: "claude", before: "working", after: "done", wantReason: turntaking.EndUnconfirmed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newTurnsFixture(t)
			a := f.registerKind(t, tc.kind, true)
			prompt := &reportedTurnPrompt{}
			f.w.terminal = prompt
			f.set("demo-lead", tc.before, 0)
			f.agents[0].Kind, f.agents[0].StatusAt = agentkind.FromRecord(tc.kind), f.now
			f.agents[0].PaneID = domainname.PaneID(a.BlockID)
			const id = "11111111-2222-3333-4444-555555555555"
			if tc.reply != "" {
				home := t.TempDir()
				t.Setenv("HOME", home)
				log := filepath.Join(home, ".gemini", "antigravity-cli", "brain", id, ".system_generated", "logs", "transcript_full.jsonl")
				if err := os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(log, []byte("{\"type\":\"USER_INPUT\"}\n{\"type\":\"PLANNER_RESPONSE\",\"content\":\""+tc.reply+"\"}\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				if tc.resumed {
					project := projectPath(t.TempDir())
					f.w.sessions = &sessionlog.Recorder{
						Log: sessionlog.At(t.TempDir()),
						Run: func() sessionlog.Run {
							return sessionlog.Run{Instance: f.w.team, Generation: f.w.generation, Project: project}
						},
						Now: f.w.clock, Report: func(err error) { t.Fatal(err) },
					}
					team := fixtureDemoTeam()
					full, err := team.Member(fixtureMemberName("lead"))
					if err != nil {
						t.Fatal(err)
					}
					start := &staffing.MemberStart{Kind: agentkind.FromProfile(tc.kind), Short: fixtureMemberName("lead").Short(), Name: full,
						Resume: &staffing.Resume{SessionKind: "id", SessionValue: id}}
					f.w.sessions.Start(reportedTurnSession{f.agents[0]}, start, f.agents[0].PaneID, f.now, sessionlog.NoReason)
				} else {
					f.agents[0].Session = staffingrex.ObserveSession("rex-turn-done", tc.kind, "id", id)
				}
			}
			signal := func() {
				t.Helper()
				sig := turnfile.Signal{Member: "lead", At: f.now, Text: "hook reply", Source: tc.kind,
					Generation: f.w.generation.String(), Attempt: a.ID, Block: a.BlockID}
				if err := turnfile.WriteSignal(f.w.signals, sig); err != nil {
					t.Fatal(err)
				}
			}
			if err := turnfile.WriteTell(f.w.tells, turnfile.Tell{From: "builder", To: "lead", At: f.now}); err != nil {
				t.Fatal(err)
			}
			f.w.tick()
			f.now = f.now.Add(time.Second)
			if tc.before != tc.after {
				f.agents[0].Status, f.agents[0].StatusAt = tc.after, f.now
			}
			f.w.tick()
			if prompt.asks != 0 || f.w.display().Why != "" {
				t.Fatal("turn ended before the hook grace")
			}
			if tc.kind == "agy" && tc.before == "working" && tc.after == "done" {
				if deadline := f.w.watch.NextDeadline(); !deadline.Equal(f.now.Add(turntaking.SignalGrace)) {
					t.Fatalf("idle watcher deadline = %v, want the hook grace", deadline)
				}
			}
			if tc.hook == "early" {
				f.now = f.now.Add(time.Second)
				signal()
				f.w.tick()
				if got := currentQuestionReply(f.w.watch.Instance().Record(), "lead"); got != "hook reply" {
					t.Fatalf("immediate hook text = %q", got)
				}
			}
			f.now = f.now.Add(turntaking.SignalGrace)
			f.w.tick()
			if tc.hook == "late" {
				f.now = f.now.Add(time.Second)
				signal()
				f.w.tick()
			}
			f.now = f.now.Add(turntaking.SignalGrace)
			f.w.tick()
			if tc.wantReply == "" {
				if f.w.display().Why != tc.wantReason || prompt.asks != 0 {
					t.Fatalf("state why = %q, asks = %d; want why %q and zero asks", f.w.display().Why, prompt.asks, tc.wantReason)
				}
			} else if got := currentQuestionReply(f.w.watch.Instance().Record(), "lead"); got != tc.wantReply || prompt.asks != 1 {
				t.Fatalf("question text = %q, asks = %d; want %q and one ask", got, prompt.asks, tc.wantReply)
			}
		})
	}
}

func currentQuestionReply(record turntaking.InstanceRecord, name string) string {
	if member := recordedTurnMember(record, name); member != nil && member.Question != nil {
		return member.Question.Turn.Reply
	}
	return ""
}
