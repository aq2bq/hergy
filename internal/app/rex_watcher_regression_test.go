package app

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func TestWatcherTreatsAnInvalidOrphanAsAnAbsentRecipient(t *testing.T) {
	for _, operation := range []string{"ask", "deliver"} {
		t.Run(operation, func(t *testing.T) {
			f := newTurnsFixture(t)
			f.register(t)
			old := &turnfile.LegacyState{Instance: "demo", Holder: "1"}
			if operation == "ask" {
				old.Asked = map[string]turnfile.LegacyQuestion{"1": {At: f.now}}
			} else {
				old.Pending = map[string][]turnfile.LegacyMessage{"1": {{From: "lead", Text: "body"}}}
			}
			if err := turnfile.WriteLegacy(f.w.watch.Path, old); err != nil {
				t.Fatal(err)
			}
			if err := f.w.load(); err != nil {
				t.Fatal(err)
			}
			// This fixture has no Rex prompt driver. Neither orphan can reach it.
			f.w.tick()
			if display := f.w.watch.Instance().DisplayReading(); display.Holder != "human" || display.Asked {
				t.Fatalf("orphaned turn = %+v", display)
			}
			if len(f.w.watch.Instance().Record().Handoffs) != 0 {
				t.Fatal("an invalid recipient remained in the model")
			}
		})
	}
}

func TestWatcherConfirmedRexDelivery(t *testing.T) {
	f := newTurnsFixture(t)
	newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	startRexTestTeam(t, serveEnv(t), "demo")
	run := teamState(t, "demo")
	driver, err := rexdriver.OpenLaunch(t.Context(), run.Staffing())
	if err != nil {
		t.Fatal(err)
	}
	f.w.terminal = driver
	f.w.generation = run.Generation()
	if _, err := f.w.prepareTurnModel(run.Staffing(), f.now); err != nil {
		t.Fatal(err)
	}
	member := f.w.watch.Instance().NamedMember("lead")
	box := func() turntaking.BoxDelivery {
		t.Helper()
		f.w.watch.Instance().RecordLegacyTell("builder", "lead", "The outline is ready.", f.now, recovery.RestoreHeldTell(member.Agent().Ref()))
		return readBoxDelivery(t, f.w.watch.Instance(), member.Agent().Ref(), f.now)
	}
	before := calls(t, filepath.Join(root, "calls"))
	batch := box()
	f.w.effects(nil).Deliver(batch, "")
	var sent struct {
		Block string `json:"Block"`
		Text  string `json:"Text"`
		Wait  bool   `json:"Wait"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, "last-prompt.json"))), &sent); err != nil {
		t.Fatal(err)
	}
	lead, ok := run.RexAttempt("demo-lead")
	display := f.w.watch.Instance().DisplayReading()
	if !ok || sent.Block != lead.BlockID || !sent.Wait || !strings.Contains(sent.Text, "The outline is ready.") ||
		display.Holder != "lead" || f.w.watch.Instance().Record().Handoffs[0].Message.State != turntaking.Delivered {
		t.Fatalf("confirmed delivery = %+v; display = %+v", sent, display)
	}
	writeFile(t, filepath.Join(root, "no-receipt-demo-lead"), "")
	f.w.effects(nil).Deliver(box(), "")
	display = f.w.watch.Instance().DisplayReading()
	if display.Holder != "human" || display.Why != turntaking.DeliveryUndelivered {
		t.Fatalf("unconfirmed delivery: holder = %q, why = %q", display.Holder, display.Why)
	}
	if got := strings.TrimPrefix(calls(t, filepath.Join(root, "calls")), before); got != "prompt demo-lead\nprompt demo-lead\n" {
		t.Fatalf("confirmation attempts = %q", got)
	}

	// Complete work requested by a member to obtain a live question.
	f.w.watch.Instance().RecordLegacyTell("builder", "lead", "", f.now, recovery.RecipientDisposition{})
	agent := member.Agent()
	readWorkingTurn(f.w.watch.Instance(), agent.Ref(), f.now)
	ref := agent.Ref()
	receipt, accepted := run.AcceptTurnDone(staffing.TurnDoneSignal{Launch: ref.Member.Launch,
		Label: ref.Member.Name, ID: ref.ID, Pane: ref.Pane, At: f.now, Text: "reply for a member"})
	if accepted != staffing.SignalAccepted {
		t.Fatal("fixture did not accept the registered hook")
	}
	var question turntaking.Question
	for _, effect := range f.w.watch.Instance().ReadPanes(turntaking.PaneReadings{
		Now: []turntaking.PaneReading{{Agent: ref, Readiness: turntaking.Idle}}, At: f.now,
		Signals: []staffing.AcceptedTurnDone{receipt},
	}) {
		if result := effect.Completion; result != nil {
			if asked, ok := result.Outcome.(turntaking.AskedOutcome); ok {
				question = asked.Question
			}
		}
	}
	if question == nil {
		t.Fatal("fixture did not start a handoff question")
	}
	f.w.effects(nil).Ask("lead", question, "")
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, "last-prompt.json"))), &sent); err != nil ||
		sent.Block != lead.BlockID || !sent.Wait || !strings.Contains(sent.Text, "builder") ||
		!strings.Contains(sent.Text, "the human") || !strings.Contains(sent.Text, "nobody") {
		t.Fatalf("handoff question = %+v, %v", sent, err)
	}
	if display := f.w.watch.Instance().DisplayReading(); display.Holder != "human" || member.Question() != nil {
		t.Fatalf("unconfirmed question stayed open: %+v", display)
	}
}

func TestWatcherSendsOnlyTheTailOfAHandoffReplyToRex(t *testing.T) {
	f := newTurnsFixture(t)
	newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	startRexTestTeam(t, serveEnv(t), "demo")
	run := teamState(t, "demo")
	driver, err := rexdriver.OpenLaunch(t.Context(), run.Staffing())
	if err != nil {
		t.Fatal(err)
	}
	f.w.terminal, f.w.generation = driver, run.Generation()
	if _, err := f.w.prepareTurnModel(run.Staffing(), f.now); err != nil {
		t.Fatal(err)
	}
	team := f.w.watch.Instance()
	lead, builder := team.NamedMember("lead"), team.NamedMember("builder")
	agent := lead.Agent()
	team.RecordLegacyTell("builder", "lead", "", f.now, recovery.RecipientDisposition{})
	readWorkingTurn(team, agent.Ref(), f.now)
	builder.Agent().ReadStatus(turntaking.Idle, f.now)
	complete := func(reply string) {
		t.Helper()
		f.now = f.now.Add(time.Second)
		ref := agent.Ref()
		notice, disposition := run.AcceptTurnDone(staffing.TurnDoneSignal{Launch: ref.Member.Launch,
			Label: ref.Member.Name, ID: ref.ID, Pane: ref.Pane, At: f.now, Text: reply})
		if disposition != staffing.SignalAccepted {
			t.Fatalf("hook was not accepted: %v", disposition)
		}
		for _, effect := range team.ReadPanes(turntaking.PaneReadings{
			Now: []turntaking.PaneReading{{Agent: ref, Readiness: turntaking.Idle}}, At: f.now,
			Signals: []staffing.AcceptedTurnDone{notice},
		}) {
			f.w.effects(nil).Perform("lead", effect)
		}
	}
	var lines []string
	for i := range 84 {
		lines = append(lines, fmt.Sprintf("reply line %03d", i))
	}
	complete(strings.Join(lines, "\n"))
	if lead.Question() == nil {
		t.Fatal("the first hook did not ask where to hand off the reply")
	}
	readWorkingTurn(team, agent.Ref(), f.now.Add(time.Second))
	complete("builder")
	var sent struct {
		Block string `json:"Block"`
		Text  string `json:"Text"`
		Wait  bool   `json:"Wait"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, "last-prompt.json"))), &sent); err != nil {
		t.Fatal(err)
	}
	recipient, ok := run.RexAttempt("demo-builder")
	if !ok || sent.Block != recipient.BlockID || !sent.Wait ||
		strings.Contains(sent.Text, lines[3]) || !strings.Contains(sent.Text, strings.Join(lines[4:], "\n")) {
		t.Fatalf("confirmed handoff to builder did not contain the last 80 lines: %+v", sent)
	}
}
