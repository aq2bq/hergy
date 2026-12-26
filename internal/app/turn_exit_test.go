package app

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/recovery"
	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func TestWatcherSettlesRegisteredExitWhenRecoveryRulesOutReplacement(t *testing.T) {
	for _, mode := range []string{"same instance", "no conversation after restart"} {
		t.Run(mode, func(t *testing.T) {
			f := newTurnsFixture(t)
			attempt := f.register(t)
			run := teamState(t, "demo")
			agent, ok := run.Staffing().Agent("demo-lead")
			if !ok {
				t.Fatal("missing fixture agent")
			}
			f.w.recovery = &turnRecovery{watch: &recoveryfile.Watch{}}
			prompt := &reportedTurnPrompt{}
			f.w.terminal = prompt
			f.set("demo-lead", "working", 1)
			if err := turnfile.WriteTell(f.w.tells, turnfile.Tell{From: "builder", To: "lead", At: f.now}); err != nil {
				t.Fatal(err)
			}
			if err := turnfile.WriteTell(f.w.tells, turnfile.Tell{From: "human", To: "lead", At: f.now.Add(time.Millisecond), Body: "queued during recovery"}); err != nil {
				t.Fatal(err)
			}
			f.w.tick()
			f.w.recovery.watch.Record.Step(agent.Ref.Member.Launch, "before", f.now, []recovery.Observation{
				{Agent: agent.Ref, Presence: recovery.Live, Report: recovery.ReadyReport},
			})
			f.agents = nil
			f.now = f.now.Add(time.Second)
			exit := turnObservation{Run: run, Recovery: []recovery.Observation{{Agent: agent.Ref, Presence: recovery.Exited}}}
			notExit := turnObservation{Run: run, Recovery: []recovery.Observation{{Agent: agent.Ref, Presence: recovery.Unavailable}}}
			if len(witnessedTurnExits(notExit)) != 0 {
				t.Fatal("missing observation was treated as an exit")
			}
			instance := recovery.ServerInstance("before")
			if mode == "no conversation after restart" {
				instance = "after"
			}
			record := &f.w.recovery.watch.Record
			record.Step(agent.Ref.Member.Launch, instance, f.now, exit.Recovery)
			f.w.tick(witnessedTurnExits(exit)...)
			handoffs := f.w.watch.Instance().Record().Handoffs
			if len(handoffs) != 2 || handoffs[0].State != turntaking.Awaiting || handoffs[1].Message.State != turntaking.Boxed {
				t.Fatalf("exit before final decision consumed pending work: %v", handoffs)
			}

			// A hook written before exit can arrive while the decision is pending.
			written := f.now.Add(-time.Millisecond)
			if err := turnfile.WriteSignal(f.w.signals, turnfile.Signal{Member: "lead", At: written, Text: "finished before exit", Source: "codex",
				Generation: f.w.generation.String(), Attempt: attempt.ID, Block: attempt.BlockID}); err != nil {
				t.Fatal(err)
			}
			f.w.tick(witnessedTurnExits(exit)...)
			if prompt.asks != 0 || len(f.w.watch.Instance().RollbackQuestions()) != 1 {
				t.Fatalf("exit should hold a late reply and its question: asks=%d, queued=%v", prompt.asks, f.w.watch.Instance().RollbackQuestions())
			}

			if instance == "after" {
				f.now = f.now.Add(recovery.ShellGrace)
				req := record.Step(agent.Ref.Member.Launch, instance, f.now, exit.Recovery)
				if req == nil || record.PrepareConversation(*req, false, staffing.ConversationCheck{}, nil) {
					t.Fatal("expected recovery to give up without a conversation")
				}
			} else {
				f.now = f.now.Add(recovery.EndGrace)
				record.Step(agent.Ref.Member.Launch, instance, f.now, exit.Recovery)
			}
			if err := f.w.load(); err != nil {
				t.Fatal(err)
			}
			f.w.tick(witnessedTurnExits(notExit)...)
			saved, old, err := turnfile.ReadInstance(f.w.watch.Path)
			if err != nil || saved == nil || old != nil {
				t.Fatalf("restore after final exit: team=%v legacy=%v err=%v", saved, old, err)
			}
			handoffs = saved.Record().Handoffs
			if len(handoffs) != 2 || handoffs[0].State != turntaking.ReturnedToOutside || handoffs[1].State != turntaking.ReturnedToOutside {
				t.Fatalf("handoffs after final exit = %v", handoffs)
			}
			if msg := handoffs[1].Message; msg.State != turntaking.Undelivered || msg.Text != "queued during recovery" {
				t.Fatalf("boxed message after exit = %v", msg)
			}
			view, err := turnfile.ReadDisplay(f.w.watch.Path)
			if err != nil || view == nil || view.Holder != "human" || view.Why != turntaking.RecipientExited {
				t.Fatalf("display after final exit = %+v, %v", view, err)
			}
			raw, err := os.ReadFile(f.w.watch.Path)
			if err != nil {
				t.Fatal(err)
			}
			var projected turnfile.LegacyState
			if err := json.Unmarshal(raw, &projected); err != nil {
				t.Fatal(err)
			}
			if len(projected.Opened) != 0 || len(projected.Pending) != 0 || len(saved.RollbackQuestions()) != 0 {
				t.Fatalf("saved obligations after final exit = %+v", projected)
			}
			hook, _ := run.AcceptTurnDone(staffing.TurnDoneSignal{Label: agent.Ref.Member.Name, Launch: agent.Ref.Member.Launch,
				ID: agent.Ref.ID, Pane: agent.Ref.Pane, At: written, Text: "finished before exit", Source: "codex"})
			signal := hook.Signal()
			signal.At = signal.At.UTC()
			if !slices.ContainsFunc(saved.Record().Hooks, func(row turntaking.HookRecord) bool {
				return row.Agent == hook.Agent() && row.Signal == signal && row.Destination == turntaking.ReplyOutside
			}) {
				t.Fatal("the accepted reply was not kept outside after the question became undeliverable")
			}
			count := saved.LogLength()
			f.w.tick(witnessedTurnExits(exit)...)
			if f.w.watch.Instance().LogLength() != count {
				t.Fatal("duplicate exit changed the turn log")
			}
			if err := turnfile.WriteTell(f.w.tells, turnfile.Tell{From: "builder", To: "lead", At: f.now, Body: "accepted during the decision"}); err != nil {
				t.Fatal(err)
			}
			f.w.tick()
			handoffs = f.w.watch.Instance().Record().Handoffs
			if len(handoffs) != 3 || handoffs[2].State != turntaking.ReturnedToOutside ||
				handoffs[2].Message.State != turntaking.Undelivered {
				t.Fatal("an accepted tell arriving after the exit decision was lost")
			}
		})
	}
}
