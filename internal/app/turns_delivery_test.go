package app

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/recovery"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

type watcherPrompt struct {
	working        bool
	questions      []i18n.AgentText
	deliveries     []i18n.AgentText
	beforeDelivery func()
}

func (p *watcherPrompt) PromptWait(_ name.Target, text i18n.AgentText, _ int) error {
	p.questions = append(p.questions, text)
	return p.recheck()
}

func (p *watcherPrompt) ConfirmPrompt(_ name.Target, text i18n.AgentText) error {
	if p.beforeDelivery != nil {
		p.beforeDelivery()
	}
	p.deliveries = append(p.deliveries, text)
	return p.recheck()
}

func (p *watcherPrompt) recheck() error {
	if p.working {
		return &staffingrex.Failure{Kind: staffingrex.Busy, Cause: errors.New("working")}
	}
	return nil
}

func TestWatcherRetriesBusyBoxInOrderAfterIdle(t *testing.T) {
	f := newTurnsFixture(t)
	f.register(t)
	f.set("demo-lead", "idle", 1)
	f.w.tick()
	instance := f.w.watch.Instance()
	member := instance.NamedMember("lead")
	for _, text := range []string{"first", "second"} {
		instance.RecordLegacyTell("builder", "lead", text, f.now, recovery.RestoreHeldTell(member.Agent().Ref()))
	}
	prompt := &watcherPrompt{working: true}
	f.w.terminal = prompt
	f.w.tick()
	box := member.Box()
	if len(box) != 2 || box[0].Text() != "first" || box[1].Text() != "second" {
		t.Fatalf("refused messages = %v, want both messages in order", box)
	}
	f.now = f.now.Add(time.Second)
	f.set("demo-lead", "working", 2)
	f.w.tick()
	if len(prompt.deliveries) != 1 {
		t.Fatalf("delivery attempts while working = %v", prompt.deliveries)
	}
	prompt.working = false
	f.now = f.now.Add(time.Second)
	f.set("demo-lead", "idle", 3)
	f.w.tick()
	want := []i18n.AgentText{"first\n\nsecond", "first\n\nsecond"}
	if !slices.Equal(prompt.deliveries, want) || len(member.Box()) != 0 {
		t.Fatalf("delivery attempts = %v, remaining box = %v", prompt.deliveries, member.Box())
	}
}

func TestWatcherRetriesBusyQuestionAfterIdle(t *testing.T) {
	f := newTurnsFixture(t)
	a := f.register(t)
	prompt := &watcherPrompt{working: true}
	f.w.terminal = prompt
	if err := turnfile.WriteTell(f.w.tells, turnfile.Tell{From: "builder", To: "lead", At: f.now}); err != nil {
		t.Fatal(err)
	}
	f.set("demo-lead", "working", 1)
	f.w.tick()
	f.now = f.now.Add(time.Second)
	f.set("demo-lead", "idle", 2)
	if err := turnfile.WriteSignal(f.w.signals, turnfile.Signal{
		Member: "lead", At: f.now, Text: "result", Source: "codex",
		Generation: f.w.generation.String(), Attempt: a.ID, Block: a.BlockID,
	}); err != nil {
		t.Fatal(err)
	}
	f.w.tick()
	restored, _, err := turnfile.ReadInstance(f.w.watch.Path)
	if err != nil || restored == nil {
		t.Fatalf("saved state after refusal: %v", err)
	}
	if questions := restored.RollbackQuestions(); len(questions) != 1 || questions[0].Reply != "result" ||
		restored.NamedMember("lead").Question() != nil || len(prompt.questions) != 1 {
		t.Fatalf("question after refusal = %v, attempts = %v", questions, prompt.questions)
	}
	f.now = f.now.Add(time.Second)
	f.set("demo-lead", "working", 3)
	f.w.tick()
	if len(prompt.questions) != 1 {
		t.Fatalf("question attempts while working = %v", prompt.questions)
	}
	prompt.working = false
	f.now = f.now.Add(time.Second)
	f.set("demo-lead", "idle", 4)
	if err := turnfile.WriteSignal(f.w.signals, turnfile.Signal{
		Member: "lead", At: f.now, Text: "intervening reply", Source: "codex",
		Generation: f.w.generation.String(), Attempt: a.ID, Block: a.BlockID,
	}); err != nil {
		t.Fatal(err)
	}
	f.w.tick()
	if got := currentQuestionReply(f.w.watch.Instance().Record(), "lead"); got != "result" ||
		len(prompt.questions) != 2 || prompt.questions[0] != prompt.questions[1] {
		t.Fatalf("current reply = %q, question attempts = %v", got, prompt.questions)
	}
}
