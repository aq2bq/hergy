package statefile_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/settings"

	"github.com/aq2bq/hergy/internal/domain/agentkind"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	s "github.com/aq2bq/hergy/internal/staffing"
	tt "github.com/aq2bq/hergy/internal/turntaking"
	turnstore "github.com/aq2bq/hergy/internal/turntaking/statefile"
	legacy "github.com/aq2bq/hergy/internal/turntaking/statefile/internal/v017"
)

const steps = 96

const seedCount = 300

// compatibilitySeeds keeps the named cases in regular gates and gives the
// scheduled compatibility run the original sequence of seeds.
func compatibilitySeeds(fullCount int, regular ...int64) []int64 {
	if os.Getenv("HERGY_NIGHTLY") != "1" {
		return regular
	}
	seeds := make([]int64, fullCount)
	for i := range seeds {
		seeds[i] = int64(i + 1)
	}
	return seeds
}

var epoch = time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

type event struct {
	Kind               string
	At                 time.Time
	Member, From, Text string
	WrittenAt          time.Time
	Gap                time.Duration
	FailDeliveryTo     string
}

func (e event) String() string {
	text := fmt.Sprintf("%4.0fs %s %s", e.At.Sub(epoch).Seconds(), e.Kind, e.Member)
	if e.From != "" {
		text += " from=" + e.From
	}
	if e.Text != "" {
		text += " text=" + e.Text
	}
	if e.FailDeliveryTo != "" {
		text += " fail-delivery-to=" + e.FailDeliveryTo
	}
	if !e.WrittenAt.IsZero() {
		text += fmt.Sprintf(" written=%.0fs", e.WrittenAt.Sub(epoch).Seconds())
	}
	return text
}

// The motifs impose the causal prerequisites for the interesting cases.
// Their order and timestamps are randomized. Every sequence includes each
// event kind rather than depending on a random draw to reach the rollback case.
func stream(random *rand.Rand) []event {
	motifs := [][]event{
		{
			{Kind: "tell", From: "lead", Member: "dev", Text: "x"},
			{Kind: "working", Member: "dev"},
			{Kind: "idle", Member: "dev"},
			{Kind: "pulse", Member: "dev"},
			{Kind: "tell", From: "spec", Member: "dev", Text: "y"},
			{Kind: "working", Member: "dev"},
			{Kind: "delayed turn-done", Member: "dev", Text: "result x"},
			{Kind: "turn-done", Member: "dev", Text: "result y"},
			{Kind: "idle", Member: "dev"},
		},
		{
			{Kind: "tell", From: "lead", Member: "dev", Text: "report"},
			{Kind: "working", Member: "dev"},
			{Kind: "turn-done", Member: "dev", Text: "finished"},
			{Kind: "idle", Member: "dev"},
			{Kind: "working", Member: "dev"},
			{Kind: "answer", Member: "dev", Text: "spec", FailDeliveryTo: "spec"},
			{Kind: "idle", Member: "dev"},
		},
		{
			{Kind: "hire", Member: "scroll", From: "lead"},
			{Kind: "tell", From: "spec", Member: "scroll", Text: "check"},
			{Kind: "working", Member: "scroll"},
			{Kind: "down", Member: "scroll"},
			{Kind: "hire", Member: "scroll", From: "lead"},
			{Kind: "roster", Member: "scroll"},
			{Kind: "down", Member: "scroll"},
		},
		{
			{Kind: "replace", Member: "dev"},
			{Kind: "working", Member: "dev"},
			{Kind: "boxed tell", From: "lead", Member: "dev", Text: "queued-a"},
			{Kind: "boxed tell", From: "spec", Member: "dev", Text: "queued-b"},
			{Kind: "idle", Member: "dev", FailDeliveryTo: "dev"},
			{Kind: "pulse", Member: "dev"},
		},
		{
			{Kind: "working", Member: "spec"},
			{Kind: "tell", From: "dev", Member: "spec", Text: "during"},
			{Kind: "blocked", Member: "spec"},
			{Kind: "done", Member: "spec", Text: "agy report"},
			{Kind: "pulse", Member: "spec", Gap: 5 * time.Second},
			{Kind: "pulse", Member: "spec", Gap: 5 * time.Second},
			{Kind: "written-late turn-done", Member: "spec", Text: "agy hook"},
		},
		{
			{Kind: "tell", From: "dev", Member: "lead", Text: "codex"},
			{Kind: "working", Member: "lead"},
			{Kind: "idle", Member: "lead"},
			{Kind: "pulse", Member: "lead"},
			{Kind: "written-late turn-done", Member: "lead", Text: "result"},
			{Kind: "tell", From: "spec", Member: "lead", Text: "next tell"},
			{Kind: "working", Member: "lead"},
			{Kind: "idle", Member: "lead"},
			{Kind: "pulse", Member: "lead"},
		},
	}
	at := epoch
	var out []event
	for len(out) < steps {
		for _, index := range random.Perm(len(motifs)) {
			var previousStop time.Time
			for _, next := range motifs[index] {
				gap := time.Duration(random.Intn(3)+1) * time.Second
				if next.Gap > 0 {
					gap = next.Gap
				} else if next.Kind == "pulse" {
					gap += 11 * time.Second
				}
				at = at.Add(gap)
				next.At, next.WrittenAt = at, at

				if next.Kind == "idle" || next.Kind == "done" {
					previousStop = at.Add(-time.Millisecond)
				}
				if next.Kind == "delayed turn-done" {
					next.WrittenAt = previousStop
				}
				out = append(out, next)
				if len(out) == steps {
					return out
				}
			}
		}
	}
	return out
}

type fixture struct {
	launch     *s.Launch
	refs       map[string]s.AgentRef
	readings   map[string]legacy.Agent
	replies    map[string]string
	next       int
	projection string
	graph      *settings.Graph
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{launch: s.Restore(s.Registration{Ref: "run-c", Instance: "diff"}), refs: make(map[string]s.AgentRef),
		readings: make(map[string]legacy.Agent), replies: make(map[string]string), projection: filepath.Join(t.TempDir(), "projection.json")}
	var nodes []settings.MemberNode
	for _, name := range []string{"dev", "lead", "spec"} {
		member, err := domainname.ParseMemberName(name)
		must(t, err)
		nodes = append(nodes, settings.MemberNode{Name: member})
		f.place(t, name, epoch, true)
	}
	f.graph = settings.NewGraph(nodes, nil, []settings.Edge{
		{From: memberNode("lead"), To: memberNode("dev")},
		{From: memberNode("dev"), To: memberNode("spec")},
		{From: memberNode("spec"), To: memberNode("lead")},
	})
	return f
}
func harness(name string) string {
	switch name {
	case "dev":
		return "claude"
	case "spec":
		return "agy"
	default:
		return "codex"
	}
}

func memberNode(name string) settings.NodeID {
	return settings.NodeID{Kind: settings.KindMember, Name: name}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) place(t *testing.T, name string, at time.Time, closeOld bool) s.ReplacementResult {
	t.Helper()
	old := f.refs[name]
	f.next++
	id := s.InvocationID(fmt.Sprintf("agent-%d", f.next))
	pane := s.PaneRef(fmt.Sprintf("fixture-pane-%d", f.next))
	kind := agentkind.FromProfile(harness(name))
	var start s.StartRequest
	var err error
	if old.ID == "" {
		start, err = f.launch.Stage(name, id, kind, s.ConversationSelection{})
	} else {
		request, requestErr := f.launch.RequestReplacement(old, "")
		if requestErr != nil {
			t.Fatal("fixture could not request replacement")
		}
		start, err = f.launch.BeginReplacement(request, id, kind)
	}
	must(t, err)
	must(t, f.launch.Place(start, "window", pane, ""))
	agent, ok := f.launch.Agent(name)
	if !ok {
		t.Fatal("fixture did not place agent")
	}
	f.refs[name] = agent.Ref
	f.readings[name] = legacy.Agent{Name: name, Status: "idle", Seq: 1, StatusAt: at, DoneCloses: name == "spec"}
	if old.ID != "" {
		oldClose := s.CloseRefused
		if closeOld {
			oldClose = s.Closed
		}
		result, err := f.launch.ReplacementClosed(agent.Ref, oldClose)
		must(t, err)
		return result
	}
	return s.ReplacementResult{}
}

func (f *fixture) roster() []s.Participation {
	hires := make(map[string]string)
	for _, hire := range f.launch.Registration().Hires {
		hires[hire.Name] = hire.From
	}
	var roster []s.Participation
	for name, ref := range f.refs {
		row := s.Participation{Label: name, Member: ref.Member, Agent: ref}
		if hirer := hires[name]; hirer != "" {
			row.Hirer = f.refs[hirer].Member
		}
		roster = append(roster, row)
	}
	slices.SortFunc(roster, func(a, b s.Participation) int { return strings.Compare(a.Label, b.Label) })
	return roster
}
func (f *fixture) snapshot() []legacy.Agent {
	var result []legacy.Agent
	for _, a := range f.readings {
		result = append(result, a)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result
}

type tick struct {
	before, now []legacy.Agent
	origin      s.AcceptedTellOrigin
	signal      s.AcceptedTurnDone
	disposition s.SignalDisposition
}

func (f *fixture) advance(t *testing.T, e event) tick {
	t.Helper()
	before := f.snapshot()
	var step tick
	ref := f.refs[e.Member]
	switch e.Kind {
	case "hire":
		if ref.ID == "" {
			f.launch.Hire(s.Hire{Name: e.Member, From: e.From, Time: e.At})
			f.place(t, e.Member, e.At, true)
			a := f.readings[e.Member]
			a.Hirer = e.From
			f.readings[e.Member] = a
		}
	case "down", "roster":
		if ref.ID != "" {
			f.launch.RemoveHire(e.Member)
			delete(f.refs, e.Member)
			delete(f.readings, e.Member)
			delete(f.replies, e.Member)
		}
	case "replace":
		f.place(t, e.Member, e.At, true)
	case "tell", "boxed tell":
		sender := f.refs[e.From]
		var ok bool
		step.origin, ok = f.launch.ResolveTellOrigin(sender.Pane, []s.PaneObservation{{Label: e.From, Pane: sender.Pane}})
		if !ok {
			t.Fatalf("fixture did not register sender: %v", e)
		}
	case "working", "idle", "done", "blocked", "pulse":
		a, ok := f.readings[e.Member]
		if ok && e.Kind != "pulse" {
			a.StatusAt, a.Seq = e.At, a.Seq+1
			a.Status = e.Kind
			if e.Kind == "done" {
				f.replies[e.Member] = e.Text
			}
			f.readings[e.Member] = a
		}
	case "turn-done", "delayed turn-done", "written-late turn-done", "answer", "internal-thread turn-done":
		report := s.TurnDoneSignal{Launch: f.launch.Ref(), Label: e.Member, ID: ref.ID, Pane: ref.Pane, At: e.WrittenAt, Source: harness(e.Member), Text: e.Text}
		if e.Kind == "internal-thread turn-done" {
			report.Conversation = s.CheckConversation("internal", s.ConversationMissing)
		}
		step.signal, step.disposition = f.launch.AcceptTurnDone(report)
	}
	step.before, step.now = before, f.snapshot()
	return step
}

type engine struct {
	old    *legacy.State
	next   *tt.Instance
	failed tt.BoxDelivery
	hook   *tt.TurnResult
}

func oldEngine() engine {
	name, err := domainname.ParseInstanceName("diff")
	if err != nil {
		panic(err)
	}
	return engine{old: &legacy.State{Team: name.Observation(), Holder: legacy.Human}}
}

func (f *fixture) newEngine() engine {
	teamInstance := tt.NewInstance(f.launch.Ref())
	teamInstance.SetParticipations(f.roster(), epoch)
	f.edges(teamInstance)
	return engine{next: teamInstance}
}

func (f *fixture) edges(teamInstance *tt.Instance) {
	var defined []tt.Edge
	for _, edge := range f.graph.DefinedEdges {
		from, to := teamInstance.Member(f.refs[edge.From.Name].Member), teamInstance.Member(f.refs[edge.To.Name].Member)
		if from != nil && to != nil {
			defined = append(defined, tt.Edge{From: from.Party(), To: to.Party()})
		}
	}
	teamInstance.SetDefinedEdges(defined)
}

func (f *fixture) apply(r *engine, e event, step tick) {
	r.failed, r.hook = nil, nil
	if r.old != nil {
		input := legacy.Input{Graph: f.graph, Before: step.before, Now: step.now, At: e.At, HookOnly: true, ReportedReply: func(name string) string { return f.replies[name] }}
		switch e.Kind {
		case "tell", "boxed tell":
			note := legacy.Tell{From: e.From, To: e.Member, At: e.At}
			if e.Kind == "boxed tell" {
				note.Body = e.Text
			}
			input.Tells = []legacy.Tell{note}
		case "turn-done", "delayed turn-done", "written-late turn-done", "answer":
			if step.signal.Valid() {
				input.Signals = []legacy.Signal{{Member: e.Member, At: e.WrittenAt, Text: e.Text, Source: harness(e.Member)}}
			}
		case "down", "roster":
			r.old.ForgetAbsent(func(name string) bool { return f.refs[name].ID != "" }, e.At)
		}
		for _, action := range legacy.Step(r.old, input) {
			if action.Kind == legacy.Deliver && action.To == e.FailDeliveryTo {
				r.old.Undelivered(e.At)
			}
		}
		return
	}
	r.next.SetParticipations(f.roster(), e.At)
	target := r.next.Member(f.refs[e.Member].Member)
	switch e.Kind {
	case "tell", "boxed tell":
		if e.Member == legacy.Human {
			r.next.RecordTell(step.origin, tt.FromOutside(tt.Human), e.Text, e.At, recovery.RecipientDisposition{})
		} else if target != nil {
			var decision recovery.RecipientDisposition
			if e.Kind == "boxed tell" {
				decision = recovery.RestoreHeldTell(f.refs[e.Member])
			}
			r.next.RecordTell(step.origin, target.Party(), e.Text, e.At, decision)
		}
	}
	input := tt.PaneReadings{Before: f.convert(step.before), Now: f.convert(step.now), At: e.At,
		Reply: func(ref s.AgentRef, _ tt.StopKind) string { return f.replies[ref.Member.Name] }}
	if step.signal.Valid() {
		input.Signals = []s.AcceptedTurnDone{step.signal}
	}
	for _, effect := range r.next.ReadPanes(input) {
		if step.signal.Valid() && effect.Agent == step.signal.Agent() && r.hook == nil && effect.Completion != nil {
			r.hook = effect.Completion
		}
		delivery := effect.Delivery
		if effect.Completion != nil {
			if delivered, ok := effect.Completion.Outcome.(tt.AnswerDeliveredOutcome); ok {
				delivery = delivered.Delivery
			}
		}
		if delivery == nil {
			continue
		}
		// ConfirmPrompt finishes in the watcher tick that emitted Deliver.
		// A later event or a different watcher never sees this ticket.
		if delivery.Messages()[0].To().Label() == e.FailDeliveryTo {
			r.next.DeliveryFailed(delivery, e.At)
			r.failed = delivery
		} else {
			r.next.DeliveryReceived(delivery)
		}
	}
}

func (f *fixture) convert(agents []legacy.Agent) []tt.PaneReading {
	var readings []tt.PaneReading
	for _, a := range agents {
		readiness := map[string]tt.Readiness{"working": tt.Working, "idle": tt.Idle, "done": tt.Done, "blocked": tt.WaitingForPermission}
		readings = append(readings, tt.PaneReading{Agent: f.refs[a.Name], Readiness: readiness[a.Status],
			Sequence: a.Seq, ReportedAt: a.StatusAt, ReportsDone: a.DoneCloses})
	}
	return readings
}

func (r engine) json(t *testing.T, path string) []byte {
	t.Helper()
	if r.next == nil {
		raw, err := json.Marshal(r.old)
		must(t, err)
		return raw
	}
	must(t, turnstore.Write(path, "diff", r.next))
	raw, err := os.ReadFile(path)
	must(t, err)
	wire := fields(t, raw)
	delete(wire, "turntaking")
	raw, err = json.Marshal(wire)
	must(t, err)
	return raw
}

func (f *fixture) switchEngine(t *testing.T, trial engine) engine {
	t.Helper()
	path := filepath.Join(t.TempDir(), "turns.json")
	if trial.old == nil {
		must(t, turnstore.Write(path, "diff", trial.next))
		old, err := legacy.Lookup(path)
		must(t, err)
		return engine{old: old}
	}
	must(t, legacy.Save(path, trial.old))
	model, old, err := turnstore.ReadInstance(path)
	must(t, err)
	if model != nil || old == nil {
		t.Fatal("a frozen writer's file must take the legacy import path")
	}
	old.Roster = turnstore.LegacyRoster{Launch: f.launch.Ref(), Name: "diff", Members: f.roster(), ReadAt: epoch}
	next, err := turnstore.ImportLegacy(*old)
	must(t, err)
	f.edges(next)
	return engine{next: next}
}

type delta struct {
	Key         string
	Main, Model json.RawMessage
}

func fields(t *testing.T, raw []byte) map[string]json.RawMessage {
	t.Helper()
	var out map[string]json.RawMessage
	must(t, json.Unmarshal(raw, &out))
	return out
}

func differences(t *testing.T, main, model []byte) []delta {
	t.Helper()
	a, b := fields(t, main), fields(t, model)
	keys := make(map[string]bool)
	for k := range a {
		keys[k] = true
	}
	for k := range b {
		keys[k] = true
	}
	var out []delta
	for k := range keys {
		// Both serializers emit struct and map keys deterministically; use
		// JSON values so output field order is never part of the comparison.
		var x, y any
		for _, item := range []struct {
			raw   json.RawMessage
			value *any
		}{{a[k], &x}, {b[k], &y}} {
			if item.raw != nil {
				dec := json.NewDecoder(bytes.NewReader(item.raw))
				dec.UseNumber()
				must(t, dec.Decode(item.value))
			}
		}
		if (a[k] == nil) != (b[k] == nil) || !reflect.DeepEqual(x, y) {
			out = append(out, delta{k, a[k], b[k]})
		}
	}
	slices.SortFunc(out, func(x, y delta) int { return strings.Compare(x.Key, y.Key) })
	return out
}

func logDifference(t *testing.T, seed int64, change int, history []event, phase string, deltas []delta) {
	t.Helper()
	var report []string
	for _, event := range history {
		report = append(report, event.String())
	}
	for _, d := range deltas {
		report = append(report, fmt.Sprintf("%s main=%s trial=%s", d.Key, d.Main, d.Model))
	}
	t.Logf("seed=%d switch=%d step=%d %s\n%s", seed, change+1, len(history), phase, strings.Join(report, "\n"))
}
