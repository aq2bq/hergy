package statefile_test

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/aq2bq/hergy/internal/recovery"
	s "github.com/aq2bq/hergy/internal/staffing"
	tt "github.com/aq2bq/hergy/internal/turntaking"
)

// The equality lane has a fixed Staffing roster. Numbers 10–15 concern
// Staffing/Recovery actions outside that lane; they are not turns exclusions.
var turnExclusions = []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 16, 18, 19, 20, 21}

func TestSection9CoverageWithoutLegacyOracle(t *testing.T) {
	cases := []struct {
		number int
		events []event
		check  func(*fixture, engine) bool
	}{
		{1, []event{
			atSecond(1, "tell", "dev", "lead", "x"), atSecond(2, "working", "dev", "", ""),
			atSecond(3, "idle", "dev", "", ""), atSecond(14, "pulse", "dev", "", ""),
		}, func(_ *fixture, m engine) bool { return m.next.DisplayTurn().Why == tt.EndUnconfirmed }},
		{2, []event{
			atSecond(1, "tell", "dev", "lead", "x"), atSecond(2, "working", "dev", "", ""),
			atSecond(3, "idle", "dev", "", ""), atSecond(14, "pulse", "dev", "", ""),
			atSecond(20, "written-late turn-done", "dev", "", "late"),
		}, func(_ *fixture, m engine) bool {
			return m.hook != nil && m.hook.Corrected && reflect.TypeOf(m.hook.Outcome) == reflect.TypeFor[tt.AskedOutcome]()
		}},
		{3, []event{
			atSecond(1, "working", "dev", "", ""), atSecond(2, "boxed tell", "dev", "lead", "x"),
			atSecond(3, "boxed tell", "dev", "spec", "y"), atSecond(4, "idle", "dev", "", ""),
		}, func(_ *fixture, m engine) bool {
			h := m.next.Record().Handoffs
			return len(h) == 2 && h[0].Message.State == tt.Delivered && h[1].Message.State == tt.Delivered
		}},
		{4, []event{
			atSecond(1, "tell", "dev", "lead", "x"), atSecond(2, "working", "dev", "", ""),
			atSecond(3, "tell", "dev", "spec", "folded"), atSecond(4, "tell", "lead", "dev", "both"),
			atSecond(5, "idle", "dev", "", ""), atSecond(6, "turn-done", "dev", "", "both"),
			atSecond(7, "working", "lead", "", ""), atSecond(17, "pulse", "dev", "", ""),
		}, func(_ *fixture, m engine) bool {
			h := m.next.Record().Handoffs
			return h[0].Turn == h[1].Turn && h[1].State == tt.Passed
		}},
		{5, []event{{Kind: "boxed tell", Member: "dev", From: "lead", Text: "x", At: atSecond(1, "", "", "", "").At, FailDeliveryTo: "dev"}},
			func(_ *fixture, m engine) bool {
				return m.failed != nil && m.next.Record().Handoffs[0].Message.State == tt.Undelivered &&
					m.next.Record().Handoffs[0].State == tt.ReturnedToOutside
			}},
		{6, []event{atSecond(1, "tell", "dev", "dev", "self")},
			func(_ *fixture, m engine) bool { return len(m.next.Record().Handoffs) == 0 }},
		{7, []event{atSecond(1, "tell", "human", "dev", "")}, func(_ *fixture, m engine) bool {
			h := m.next.Record().Handoffs
			return len(h) == 1 && h[0].State == tt.ReturnedToOutside && h[0].Message == nil
		}},
		{8, []event{
			atSecond(1, "hire", "scroll", "lead", ""), atSecond(2, "tell", "scroll", "lead", "old"),
			atSecond(3, "down", "scroll", "", ""), atSecond(4, "hire", "scroll", "lead", ""),
		}, func(f *fixture, m engine) bool {
			h := m.next.Record().Handoffs[0]
			return h.State == tt.Removed && h.To.Member.Ref != f.refs["scroll"].Member
		}},
		{9, []event{atSecond(1, "working", "dev", "", "")}, func(f *fixture, m engine) bool {
			return recordedMember(m.next.Record(), f.refs["dev"].Member).Agent.Current.Start == tt.SeenMidTurnInference &&
				m.next.DisplayTurn().Since.IsZero()
		}},
		{16, nil, func(f *fixture, m engine) bool {
			old := f.refs["dev"]
			result := f.place(t, "dev", epoch, false)
			origin, allowed := f.launch.ResolveTellOrigin(old.Pane, nil)
			return result.Valid() && result.Replacement().Stage == s.CleanupPending && !allowed &&
				m.next.RecordTell(origin, m.next.Member(f.refs["lead"].Member).Party(), "unregistered", epoch, recovery.RecipientDisposition{}) == nil
		}},
		{18, []event{
			atSecond(1, "tell", "dev", "lead", "x"), atSecond(2, "working", "dev", "", ""),
			atSecond(3, "tell", "lead", "spec", "parallel"), atSecond(4, "idle", "dev", "", ""),
			atSecond(5, "turn-done", "dev", "", "reply"),
		}, func(_ *fixture, m engine) bool { return m.next.DisplayTurn().From.Label() == "lead" }},
		{19, []event{
			atSecond(1, "tell", "dev", "lead", "x"), atSecond(2, "working", "dev", "", ""),
			atSecond(3, "idle", "dev", "", ""), atSecond(4, "tell", "dev", "spec", "y"),
			atSecond(5, "working", "dev", "", ""), atSecond(7, "delayed turn-done", "dev", "", "old reply"),
		}, func(_ *fixture, m engine) bool {
			return m.hook != nil && m.hook.Corrected && reflect.TypeOf(m.hook.Outcome) == reflect.TypeFor[tt.QuestionBoxedOutcome]()
		}},
		{20, []event{
			atSecond(1, "working", "spec", "", ""), atSecond(2, "tell", "spec", "dev", "mid-turn"),
			atSecond(5, "done", "spec", "", "agy fallback"), atSecond(10, "pulse", "spec", "", ""),
			atSecond(15, "pulse", "spec", "", ""),
		}, func(f *fixture, m engine) bool {
			q := recordedMember(m.next.Record(), f.refs["spec"].Member).Question
			return q != nil && q.Turn.Reply == "agy fallback" && m.next.DisplayTurn().Since.Equal(atSecond(15, "", "", "", "").At)
		}},
		{21, []event{
			atSecond(1, "tell", "spec", "lead", "x"), atSecond(2, "working", "spec", "", ""),
			atSecond(3, "idle", "spec", "", ""), atSecond(4, "turn-done", "spec", "", "reply"),
			atSecond(5, "working", "spec", "", ""), atSecond(6, "done", "spec", "", ""),
			atSecond(7, "answer", "spec", "", "human"),
		}, func(f *fixture, m engine) bool {
			return m.hook != nil && reflect.TypeOf(m.hook.Outcome) == reflect.TypeFor[tt.ReturnedToOutsideOutcome]() &&
				m.next.Member(f.refs["spec"].Member).Question() == nil
		}},
		{21, []event{
			atSecond(1, "working", "spec", "", ""), atSecond(2, "idle", "spec", "", ""),
			atSecond(3, "turn-done", "spec", "", ""), atSecond(4, "tell", "spec", "lead", "new request"),
			atSecond(5, "working", "spec", "", ""), atSecond(6, "done", "spec", "", ""),
			atSecond(7, "turn-done", "spec", "", "new reply"),
		}, func(f *fixture, m engine) bool {
			q := recordedMember(m.next.Record(), f.refs["spec"].Member).Question
			return m.hook != nil && reflect.TypeOf(m.hook.Outcome) == reflect.TypeFor[tt.AskedOutcome]() && q != nil && q.Turn.Reply == "new reply"
		}},
		{22, []event{
			atSecond(1, "working", "lead", "", ""),
			atSecond(2, "internal-thread turn-done", "lead", "", "internal middle of turn"),
			atSecond(3, "idle", "lead", "", ""),
			atSecond(4, "turn-done", "lead", "", "first reply"),
			atSecond(5, "tell", "lead", "dev", "next request"),
			atSecond(6, "working", "lead", "", ""),
			atSecond(7, "internal-thread turn-done", "lead", "", "internal during next turn"),
		}, func(f *fixture, m engine) bool {
			record := m.next.Record()
			current := recordedMember(record, f.refs["lead"].Member).Agent.Current
			h := record.Handoffs
			return current != nil && current.End == nil && len(h) == 1 && h[0].Turn == current && h[0].State == tt.Awaiting
		}},
	}
	counts := make(map[int]int)
	covered := make(map[int]bool)
	for _, c := range cases {
		covered[c.number] = true
		t.Run(fmt.Sprint(c.number), func(t *testing.T) {
			f := newFixture(t)
			model := f.newEngine()
			for i, e := range c.events {
				if c.number == 19 && e.Kind == "delayed turn-done" {
					e.WrittenAt = c.events[2].At
				}
				step := f.advance(t, e)
				if c.number == 9 {
					step.before = nil
				}
				if c.number == 21 && e.Kind == "done" && !crossTurnReport21(c.events[:i], e) {
					t.Fatal("expected the §9-21 sequence to be excluded from the equality lane")
				}
				if e.Kind == "internal-thread turn-done" {
					if step.disposition != s.InternalThreadSignal || step.signal.Valid() {
						t.Fatalf("Staffing admitted an internal-thread hook: %s", e)
					}
					before := model.next.Record()
					f.apply(&model, e, step)
					if !reflect.DeepEqual(before, model.next.Record()) {
						t.Fatalf("internal-thread hook changed the model: %s", e)
					}
					continue
				}
				f.apply(&model, e, step)
				if step.signal.Valid() {
					if !recordedHook(model.next.Record(), step.signal) {
						t.Fatalf("lost accepted reply: %s", e)
					}
				}
				for _, h := range model.next.Record().Handoffs {
					if h.From == h.To {
						t.Fatalf("self handoff: %s", e)
					}
				}
			}
			if !c.check(f, model) {
				t.Fatal("scenario was not reproduced")
			}
			counts[c.number]++
		})
	}
	for _, number := range turnExclusions {
		if !covered[number] {
			t.Errorf("§9-%d was excluded without a witness", number)
		}
	}
	t.Logf("section 9 witnessed counts %v", counts)
}
