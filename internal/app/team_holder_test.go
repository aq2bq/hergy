package app

import (
	"bytes"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func teamHolderWatcher(t *testing.T, relay *teamRelay, studio, audit staffingfile.Reading) (*turnWatcher, func(string)) {
	t.Helper()
	from, err := relay.recipient(studio, staffing.TeamAddress{Instance: studio.Name()})
	if err != nil {
		t.Fatal(err)
	}
	to, err := relay.recipient(audit, staffing.TeamAddress{Instance: audit.Name()})
	if err != nil {
		t.Fatal(err)
	}
	def, err := registeredTemplate(relay.cat, studio)
	if err != nil {
		t.Fatal(err)
	}
	part, ok := participation(studio, from.member)
	if !ok {
		t.Fatal("missing sender")
	}
	invocation, ok := studio.Staffing().Agent(part.Member.Name)
	if !ok {
		t.Fatal("missing sender agent")
	}
	w := newTurnWatcher(studio.Name(), def.Graph, &watcherPrompt{}, turnfile.Path(relay.dir, "studio"), &bytes.Buffer{})
	w.relay, w.generation = relay, studio.Generation()
	w.tells, w.signals = turnfile.TellDir(relay.dir, "studio"), turnfile.SignalDir(relay.dir, "studio")
	now := time.Unix(100, 0).UTC()
	w.clock = func() time.Time { return now }
	agent := staffingrex.Agent{Name: name.Observe(part.Member.Name), PaneID: name.PaneID(part.Agent.Pane), Kind: invocation.Kind}
	w.read = func() ([]staffingrex.InstanceTab, []staffingrex.Agent, bool, error) {
		return nil, []staffingrex.Agent{agent}, true, nil
	}
	step := func(status string) {
		now = now.Add(time.Second)
		agent.Seq++
		agent.Status, agent.StatusAt = status, now
		w.tick()
	}
	step("idle")
	step("working")
	if err := turnfile.WriteTell(w.tells, turnfile.Tell{
		From: part.Label, To: "human", At: now, OriginPane: string(part.Agent.Pane), OriginMember: part.Member,
		TeamAddress: to.address, TeamMember: to.member,
	}); err != nil {
		t.Fatal(err)
	}
	if err := turnfile.WriteSignal(w.signals, turnfile.Signal{
		Member: part.Label, At: now.Add(time.Second), Text: "sent", Source: invocation.Kind.String(),
		Generation: studio.Generation().String(), Attempt: string(part.Agent.ID), Block: string(part.Agent.Pane),
	}); err != nil {
		t.Fatal(err)
	}
	step("idle")
	if got := w.display(); got.Holder != "@audit" {
		t.Fatalf("fixture did not pass to audit: %+v", got)
	}
	return w, step
}

func TestWatcherReturnsTeamHeldTurnWhenItsRelationEnds(t *testing.T) {
	for _, tc := range []struct {
		name, holder string
		why          turntaking.OutsideReason
	}{
		{"related", "@audit", ""},
		{"down", "human", turntaking.RecipientExited},
		{"unlink", "human", ""},
		{"new launch of the same name", "human", turntaking.RecipientExited},
		{"different peer", "human", ""},
		{"unreadable relations", "@audit", ""},
		{"local turn starts", "lead", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			relay, studio, audit, design := teamRelayFixture(t)
			w, step := teamHolderWatcher(t, &relay, studio, audit)
			before := w.watch.Instance().LogLength()
			down := func() {
				t.Helper()
				at := w.clock()
				outcome, _ := audit.Staffing().PlanDown().CheckClosed(nil, at, at)
				result, err := finishDownRun(audit.Staffing(), audit.Name().String(), outcome)
				if err != nil || result.RelationErr != nil {
					t.Fatalf("down: %+v, %v", result, err)
				}
			}
			unlink := func() {
				t.Helper()
				if err := relay.store.Unlink(studio.Run(), audit.Run()); err != nil {
					t.Fatal(err)
				}
			}
			link := func(peer staffingfile.Reading) {
				t.Helper()
				if err := relay.store.Link(staffing.Relation{Kind: staffing.Pair, A: studio.Run(), B: peer.Run()}); err != nil {
					t.Fatal(err)
				}
			}
			status := "idle"
			switch tc.name {
			case "down":
				down()
			case "unlink":
				unlink()
			case "new launch of the same name":
				down()
				seedTopologyRun(t, "audit")
				restarted := teamState(t, "audit")
				if restarted.Generation() == audit.Generation() {
					t.Fatal("the launch was not replaced")
				}
				link(restarted)
			case "different peer":
				unlink()
				link(design)
			case "unreadable relations":
				writeFile(t, filepath.Join(relay.dir, "relations.json"), "[")
			case "local turn starts":
				unlink()
				status = "working"
			}
			step(status)
			saved, err := turnfile.ReadDisplay(w.watch.Path)
			if err != nil || saved == nil || saved.Holder != tc.holder || saved.Why != tc.why ||
				(tc.holder == "human" && saved.From != "lead") {
				t.Fatalf("saved display = %+v, %v; want holder %q, reason %q", saved, err, tc.holder, tc.why)
			}
			after := w.watch.Instance().LogLength()
			if tc.holder == "human" {
				log := w.watch.Instance().Record().Log
				if last := log[len(log)-1]; after != before+1 || last.Kind != turntaking.TurnResolved || last.Resolution != turntaking.TurnReturnedToOutside {
					t.Fatalf("missing one return in the existing log format: %+v", last)
				}
			}
			step(status)
			if w.watch.Instance().LogLength() != after {
				t.Fatal("the same observation added another log entry")
			}
			if tc.holder == "human" && strings.Count(w.out.(*bytes.Buffer).String(), "The handoff to @audit ended.") != 1 {
				t.Fatalf("watcher log = %q, want one team handoff return", w.out)
			}
		})
	}
}

func TestWatcherOffersParentAndDeliversHumanAnswer(t *testing.T) {
	for _, lang := range []string{"en", "ja"} {
		t.Run(lang, func(t *testing.T) {
			checkParentQuestion(t, lang, "lead", false)
		})
	}
}

func TestWatcherChildQuestionWithoutHumanEdge(t *testing.T) {
	for _, lang := range []string{"en", "ja"} {
		t.Run(lang+"/normal", func(t *testing.T) {
			checkParentQuestion(t, lang, "builder", false)
		})
		t.Run(lang+"/direct", func(t *testing.T) {
			checkParentQuestion(t, lang, "builder", true)
		})
	}
}

func checkParentQuestion(t *testing.T, lang, member string, direct bool) {
	t.Helper()
	relay, child, _, parent := teamRelayFixture(t)
	if lang == "ja" {
		inJapanese(t)
	}
	if err := relay.store.Link(staffing.Relation{Kind: staffing.ParentChild, A: parent.Run(), B: child.Run()}); err != nil {
		t.Fatal(err)
	}
	var recipient, sender staffing.Participation
	for _, part := range child.Staffing().Participations() {
		if part.Label == member {
			recipient = part
		} else {
			sender = part
		}
	}
	invocation, ok := child.Staffing().Agent(recipient.Member.Name)
	if !ok || sender.Label == "" {
		t.Fatal("missing child participation")
	}
	prompt, log := &watcherPrompt{}, &bytes.Buffer{}
	w := newTurnWatcher(child.Name(), starterGraph(), prompt, turnfile.Path(relay.dir, child.Name().String()), log)
	w.relay, w.generation = &relay, child.Generation()
	w.tells, w.signals = turnfile.TellDir(relay.dir, child.Name().String()), turnfile.SignalDir(relay.dir, child.Name().String())
	now := time.Unix(100, 0).UTC()
	w.clock = func() time.Time { return now }
	agent := staffingrex.Agent{Name: name.Observe(recipient.Member.Name), PaneID: name.PaneID(recipient.Agent.Pane), Kind: invocation.Kind}
	w.read = func() ([]staffingrex.InstanceTab, []staffingrex.Agent, bool, error) {
		return nil, []staffingrex.Agent{agent}, true, nil
	}
	tick := func(status, reply string) {
		t.Helper()
		now = now.Add(time.Second)
		agent.Seq++
		agent.Status, agent.StatusAt = status, now
		if reply != "" {
			if err := turnfile.WriteSignal(w.signals, turnfile.Signal{Member: recipient.Label, At: now, Text: reply,
				Source: invocation.Kind.String(), Generation: child.Generation().String(),
				Attempt: string(recipient.Agent.ID), Block: string(recipient.Agent.Pane)}); err != nil {
				t.Fatal(err)
			}
		}
		w.tick()
	}
	tick("idle", "")
	instance := w.watch.Instance()
	if direct {
		instance.ReadPanes(turntaking.PaneReadings{At: now,
			Before: []turntaking.PaneReading{{Agent: sender.Agent, Readiness: turntaking.Idle}},
			Now:    []turntaking.PaneReading{{Agent: sender.Agent, Readiness: turntaking.Working}},
		})
		if !instance.DirectHumanActive() {
			t.Fatal("direct input did not start a dialogue")
		}
	}
	if err := turnfile.WriteTell(w.tells, turnfile.Tell{From: sender.Label, To: recipient.Label, At: now}); err != nil {
		t.Fatal(err)
	}
	tick("working", "")
	tick("idle", "work result")
	if len(prompt.questions) != 1 {
		t.Fatalf("questions = %v, log = %s", prompt.questions, log)
	}
	question := string(prompt.questions[0])
	choices := instance.NamedMember(member).Question().Input().Choices
	human := slices.Contains(choices, turntaking.FromOutside(turntaking.Human))
	parentChoice := slices.ContainsFunc(choices, func(choice turntaking.Party) bool { return choice.Label() == "@design" })
	if humanText := strings.Contains(question, "human") || strings.Contains(question, "人間"); human != direct || humanText != direct {
		t.Errorf("direct=%t, choices=%v, question=%q", direct, choices, question)
	}
	hasEdge := member == "lead"
	if parentChoice != hasEdge || strings.Contains(question, "@design") != hasEdge || strings.Contains(question, "@audit") != hasEdge {
		t.Errorf("human edge=%t, choices=%v, question=%q", hasEdge, choices, question)
	}
	nobody := "nobody"
	if lang == "ja" {
		nobody = "誰にも"
	}
	if !slices.Contains(choices, turntaking.NoOne()) || !strings.Contains(question, nobody) || !strings.Contains(question, sender.Label) {
		t.Errorf("missing sender or nobody: choices=%v, question=%q", choices, question)
	}
	if !hasEdge {
		return
	}
	tick("working", "")
	tick("idle", "人間")
	items, err := turnfile.ReadInbox(turnfile.InboxDir(relay.dir, parent.Name().String()))
	if err != nil || len(items) != 1 || !strings.Contains(items[0].Message.Text, "work result") ||
		!strings.Contains(log.String(), "@design") || w.display().Holder != "@design" {
		t.Fatalf("turn = %+v, parent inbox = %v, err = %v, log = %s", w.display(), items, err, log)
	}
}
