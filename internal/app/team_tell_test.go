package app

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/statefile"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func teamRelayFixture(t *testing.T) (teamRelay, staffingfile.Reading, staffingfile.Reading, staffingfile.Reading) {
	t.Helper()
	newFixture(t)
	start := func(instance string, block int) staffingfile.Reading {
		t.Helper()
		root := t.TempDir()
		if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
			t.Fatalf("git init: %v: %s", err, out)
		}
		t.Chdir(root)
		mustRun(t, "new", "demo")
		seedTopologyRun(t, instance)
		placeTopologyPanes(t, instance, block)
		return teamState(t, instance)
	}
	studio, audit, design := start("studio", 1), start("audit", 10), start("design", 20)
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := statefile.DefaultDir()
	if err != nil {
		t.Fatal(err)
	}
	relay := teamRelay{store: store, dir: dir, cat: serveEnv(t).Catalog(source.Disk{})}
	if err := store.Link(staffing.Relation{Kind: staffing.Pair, A: studio.Run(), B: audit.Run()}); err != nil {
		t.Fatal(err)
	}
	return relay, studio, audit, design
}

func TestTeamRelayChecksRelationshipAndInboxReaderAcrossProjects(t *testing.T) {
	relay, studio, audit, design := teamRelayFixture(t)
	dir, store := relay.dir, relay.store
	entry := func(run staffingfile.Reading) teamEndpoint {
		t.Helper()
		endpoint, err := relay.recipient(run, staffing.TeamAddress{Instance: run.Name()})
		if err != nil || endpoint.member.Name != run.Name().String()+"-lead" {
			t.Fatalf("entry for %s = %+v, %v", run.Name(), endpoint, err)
		}
		return endpoint
	}
	from, to, unrelated := entry(studio), entry(audit), entry(design)
	part, ok := participation(studio, from.member)
	if !ok {
		t.Fatal("missing studio caller")
	}
	t.Setenv("REX_BLOCK", string(part.Agent.Pane))
	plan, err := Tell(t.Context(), TellInput{MemberInput: MemberInput{
		Env: serveEnv(t), Member: "@audit", Dry: true,
	}, Body: "dry run"})
	if err != nil || plan.To.String() != "@audit" || plan.Queued {
		t.Fatalf("dry plan = %+v, %v", plan, err)
	}
	if items, err := turnfile.ReadInbox(turnfile.InboxDir(dir, audit.Name().String())); err != nil || len(items) != 0 {
		t.Fatalf("dry run wrote to audit's inbox: %v, %v", items, err)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := relay.deposit(from, unrelated, "blocked", now); err == nil {
		t.Fatal("sent to an unrelated team")
	}
	if items, err := turnfile.ReadInbox(turnfile.InboxDir(dir, design.Name().String())); err != nil || len(items) != 0 {
		t.Fatalf("unrelated inbox = %v, %v", items, err)
	}
	old, err := turnfile.HoldWatcher(dir, audit.Name())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = old.Close() })
	if err := relay.deposit(from, to, "old watcher", now); err == nil {
		t.Fatal("old watcher accepted a team tell")
	}
	inbox := turnfile.InboxDir(dir, audit.Name().String())
	owner, err := turnfile.TryWatchInbox(inbox)
	if err != nil || owner == nil {
		t.Fatalf("inbox lock = %v, %v", owner, err)
	}
	t.Cleanup(func() { _ = owner.Close() })
	inJapanese(t)
	if err := relay.deposit(from, to, "report", now); err != nil {
		t.Fatal(err)
	}
	items, err := turnfile.ReadInbox(inbox)
	if err != nil || len(items) != 1 || items[0].Message.Sender != from.member ||
		items[0].Message.Address.String() != "@studio" || items[0].Message.Recipient != to.member {
		t.Fatalf("audit inbox = %v, %v", items, err)
	}
	if got := items[0].Message.Text; !strings.Contains(got, "studio の lead より") ||
		!strings.Contains(got, `hergy tell @studio "<本文>"`) {
		t.Fatalf("Japanese team message = %q", got)
	}
	if err := relay.deposit(to, from, "reply", now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := store.Unlink(studio.Run(), audit.Run()); err != nil {
		t.Fatal(err)
	}
	if err := relay.deposit(to, from, "after unlink", now.Add(2*time.Second)); err == nil {
		t.Fatal("sent an answer after unlink")
	}
	outcome, _ := audit.Staffing().PlanDown().CheckClosed(nil, now, now)
	if _, err := finishDownRun(audit.Staffing(), audit.Name().String(), outcome); err != nil {
		t.Fatal(err)
	}
	if items, err := turnfile.ReadInbox(inbox); err != nil || len(items) != 0 {
		t.Fatalf("down left accepted inbox items: %v, %v", items, err)
	}
	if err := relay.deposit(from, to, "after down", now.Add(3*time.Second)); err == nil {
		t.Fatal("sent to a stopped launch")
	}
}

func TestTeamTellDryChecksRelationsForRegisteredCallers(t *testing.T) {
	_, studio, _, _ := teamRelayFixture(t)
	part := studio.Staffing().Participations()[0]
	t.Setenv("REX_BLOCK", string(part.Agent.Pane))
	argv := []string{"tell", "lead", "report", "--from", "lead", "--team", "design"}
	_, sendErr, sendCode := run(argv...)
	_, dryErr, dryCode := run(append(argv, "--dry")...)
	if sendCode == 0 || dryCode != sendCode || dryErr != sendErr || !strings.Contains(dryErr, "no active relation") {
		t.Fatalf("send: exit %d, %q; dry: exit %d, %q", sendCode, sendErr, dryCode, dryErr)
	}
	if got := mustRun(t, "tell", "lead", "report", "--team", "audit", "--dry"); !strings.Contains(got, "would send to @audit") {
		t.Fatalf("related dry run = %q", got)
	}

	t.Setenv("REX_BLOCK", "block:01a27827-3a33-7c5c-b1d2-0000000000ff")
	if got := mustRun(t, append(argv, "--dry")...); !strings.Contains(got, "would send to design-lead") {
		t.Fatalf("unregistered dry run = %q", got)
	}
}

func TestTeamCandidatesKeepReadableCounterpartsAndReportFailuresOnce(t *testing.T) {
	relay, studio, _, design := teamRelayFixture(t)
	if err := relay.store.Link(staffing.Relation{Kind: staffing.ParentChild, A: design.Run(), B: studio.Run()}); err != nil {
		t.Fatal(err)
	}
	def, err := registeredTemplate(relay.cat, design)
	if err != nil {
		t.Fatal(err)
	}
	templatePath := filepath.Join(def.Dir, "team.yaml")
	template := readFile(t, templatePath)
	relationsPath := filepath.Join(relay.dir, "relations.json")
	relations := readFile(t, relationsPath)

	def, err = registeredTemplate(relay.cat, studio)
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	w := newTurnWatcher(studio.Name(), def.Graph, nil, turnfile.Path(relay.dir, studio.Name().String()), &log)
	w.relay = &relay
	if _, err := w.watch.Prepare(studio.Generation(), studio.Name().String(), studio.Staffing().Participations(), time.Now()); err != nil {
		t.Fatal(err)
	}
	candidates := func() (turntaking.TeamCandidates, map[staffing.Run]error) {
		t.Helper()
		relations, err := relay.store.Relations()
		if err != nil {
			t.Fatal(err)
		}
		return relay.teamCandidates(studio.Run(), relations)
	}
	apply := func(wantError bool) {
		t.Helper()
		if _, err := w.applyTeamCandidates(studio.Run()); (err != nil) != wantError {
			t.Fatalf("candidate relation read error = %v, want error = %t", err, wantError)
		}
	}
	checkErrors := func(peer, snapshot int) {
		t.Helper()
		got := log.String()
		if strings.Count(got, "relations cannot be read: design:") != peer ||
			strings.Count(got, "relations cannot be read: "+relationsPath+":") != snapshot {
			t.Fatalf("want %d peer errors and %d snapshot errors, got %q", peer, snapshot, got)
		}
	}

	writeFile(t, templatePath, "broken: [")
	choices, failures := candidates()
	if len(failures) != 1 || choices.Parent != (turntaking.Party{}) || choices.Pair.Label() != "@audit" {
		t.Fatalf("partial choices = %v, failures = %v", choices, failures)
	}
	apply(false)
	apply(false)
	checkErrors(1, 0)
	writeFile(t, templatePath, "members: false")
	apply(false)
	writeFile(t, templatePath, "broken: [")
	apply(false)
	checkErrors(2, 0)

	writeFile(t, relationsPath, "[")
	apply(true)
	apply(true)
	checkErrors(2, 1)
	writeFile(t, relationsPath, "{}")
	apply(true)
	writeFile(t, relationsPath, "[")
	apply(true)
	checkErrors(2, 2)
	writeFile(t, relationsPath, relations)
	apply(false)
	checkErrors(2, 2)

	writeFile(t, templatePath, template)
	choices, failures = candidates()
	if len(failures) != 0 || choices.Parent.Label() != "@design" || choices.Pair.Label() != "@audit" {
		t.Fatalf("recovered choices = %v, failures = %v", choices, failures)
	}
	apply(false)
	writeFile(t, templatePath, "broken: [")
	apply(false)
	writeFile(t, relationsPath, "[")
	apply(true)
	checkErrors(3, 3)
}

func TestWatcherTeamQuestionRoutesOriginalReplyOrReturnsItOutside(t *testing.T) {
	for _, tc := range []struct {
		label  string
		unlink bool
	}{{"accept", false}, {"unlink", true}} {
		t.Run(tc.label, func(t *testing.T) {
			relay, studio, audit, _ := teamRelayFixture(t)
			endpoint := func(run staffingfile.Reading) teamEndpoint {
				t.Helper()
				p, err := relay.recipient(run, staffing.TeamAddress{Instance: run.Name()})
				if err != nil {
					t.Fatal(err)
				}
				return p
			}
			from, to := endpoint(studio), endpoint(audit)
			now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			if err := relay.deposit(from, to, "request", now); err != nil {
				t.Fatal(err)
			}
			def, err := registeredTemplate(relay.cat, audit)
			if err != nil {
				t.Fatal(err)
			}
			part, ok := participation(audit, to.member)
			if !ok {
				t.Fatal("missing audit entry member")
			}
			invocation, ok := audit.Staffing().Agent(part.Member.Name)
			if !ok {
				t.Fatal("missing audit agent")
			}
			var log bytes.Buffer
			prompt := &watcherPrompt{}
			w := newTurnWatcher(audit.Name(), def.Graph, prompt, turnfile.Path(relay.dir, "audit"), &log)
			w.generation, w.relay = audit.Generation(), &relay
			w.inbox, w.signals = turnfile.InboxDir(relay.dir, "audit"), turnfile.SignalDir(relay.dir, "audit")
			w.clock = func() time.Time { return now }
			t.Cleanup(w.closeInbox)
			agent := staffingrex.Agent{Name: name.Observe(part.Member.Name), PaneID: name.PaneID(part.Agent.Pane), Kind: invocation.Kind, Status: "idle", Seq: 1}
			w.read = func() ([]staffingrex.InstanceTab, []staffingrex.Agent, bool, error) {
				return nil, []staffingrex.Agent{agent}, true, nil
			}
			w.tick()
			if len(prompt.deliveries) != 1 || !strings.Contains(string(prompt.deliveries[0]), "@studio") {
				t.Fatalf("delivery without an outside reply address: %v", prompt.deliveries)
			}
			step := func(status, reply string) {
				t.Helper()
				now = now.Add(time.Second)
				agent.Seq++
				agent.Status, agent.StatusAt = status, now
				if reply != "" {
					if err := turnfile.WriteSignal(w.signals, turnfile.Signal{
						Member: part.Label, At: now, Text: reply, Source: invocation.Kind.String(),
						Generation: audit.Generation().String(), Attempt: string(part.Agent.ID), Block: string(part.Agent.Pane),
					}); err != nil {
						t.Fatal(err)
					}
				}
				w.tick()
			}
			step("working", "")
			step("idle", "original result")
			if len(prompt.questions) != 1 || !strings.Contains(string(prompt.questions[0]), "@studio") {
				t.Fatalf("question without the outside candidate: %v", prompt.questions)
			}
			if tc.unlink {
				if err := relay.store.Unlink(studio.Run(), audit.Run()); err != nil {
					t.Fatal(err)
				}
			}
			step("working", "")
			step("idle", "@studio")
			items, err := turnfile.ReadInbox(turnfile.InboxDir(relay.dir, "studio"))
			if err != nil {
				t.Fatal(err)
			}
			view := w.display()
			if tc.unlink {
				if len(items) != 0 || view.Why != turntaking.DeliveryUndelivered || !strings.Contains(log.String(), "original result") {
					t.Fatalf("unlinked answer: inbox=%v turn=%+v log=%q", items, view, log.String())
				}
			} else if len(items) != 1 || !strings.Contains(items[0].Message.Text, "original result") || view.Holder != "@studio" || view.OutsideHolding() {
				t.Fatalf("accepted answer: inbox=%v turn=%+v", items, view)
			}
			if other, err := turnfile.ReadDisplay(turnfile.Path(relay.dir, "studio")); err != nil || other != nil {
				t.Fatalf("sending changed studio's turn: %+v, %v", other, err)
			}
		})
	}
}
