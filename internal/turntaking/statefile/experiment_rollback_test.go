package statefile_test

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"

	tt "github.com/aq2bq/hergy/internal/turntaking"
	turnstore "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

// Run all rollback cuts even when the first-difference comparison stopped
// before the cut. Check the obligations in the source Team against what the
// actual legacy decoder has, then continue with the real Step.
func TestTurnsRollbackCompletes(t *testing.T) {
	// The cuts follow worker down (1), include a queued O1 question (3),
	// and retain both an O1 notice and boxed tells (87).
	seeds := compatibilitySeeds(seedCount, 1, 3, 87)
	losses := make(map[string]int)
	completed, withNotice, questionsListed := 0, 0, 0
	for _, seed := range seeds {
		random := rand.New(rand.NewSource(seed))
		events := stream(random)
		change := 1 + random.Intn(len(events)-1)
		f := newFixture(t)
		writer := f.newEngine()
		for i, e := range events {
			if i == change {
				loaded := f.switchEngine(t, writer)
				notices := writer.next.RollbackQuestions()
				if len(notices) != 0 {
					withNotice++
					questionsListed += len(notices)
					if withNotice == 1 {
						t.Logf("O1 seed=%d cut=%d questions=%+v", seed, i, notices)
					}
				}
				loss := rollbackLosses(t, f, writer, loaded)
				if len(loss) != 0 {
					losses[strings.Join(loss, "; ")]++
					t.Logf("seed=%d cut=%d missing=%v", seed, i, loss)
				}
				writer = loaded
			}
			f.apply(&writer, e, f.advance(t, e))
		}
		completed++
	}
	t.Logf("completed=%d/%d rollback snapshot losses=%v O1 switches=%d questions listed=%d",
		completed, len(seeds), losses, withNotice, questionsListed)
	if questionsListed == 0 {
		t.Fatal("no queued question reached a rollback cut")
	}
	if len(losses) != 0 {
		t.Fail()
	}
}

func rollbackLosses(t *testing.T, f *fixture, writer, loaded engine) []string {
	t.Helper()
	var legacy turnstore.LegacyState
	must(t, json.Unmarshal(loaded.json(t, f.projection), &legacy))

	// Match each awaiting opening at most once, including same-sender repeats.
	seen := make(map[[2]string]int)
	for _, h := range writer.next.Handoffs() {
		if h.State() != tt.Awaiting {
			continue
		}
		msg := h.Message()
		if msg != nil && msg.State() == tt.Boxed {
			continue // verified as a message, in order, below
		}
		seen[[2]string{h.From().Label(), h.To().Label()}]++
	}
	var loss []string
	for pair, want := range seen {
		got := 0
		for _, opening := range legacy.Opened[pair[1]] {
			if opening.By == pair[0] {
				got++
			}
		}
		if got < want {
			loss = append(loss, fmt.Sprintf("Awaiting %s→%s (%d of %d)", pair[0], pair[1], got, want))
		}
	}
	for name, ref := range f.refs {
		member := writer.next.Member(ref.Member)
		if member == nil {
			continue
		}
		var box []turnstore.LegacyMessage
		for _, msg := range member.Box() {
			box = append(box, turnstore.LegacyMessage{From: msg.From().Label(), At: msg.At(), Text: msg.Text(), Direct: msg.Delivery() == tt.DirectTell})
		}
		if !slices.Equal(box, legacy.Pending[name]) {
			loss = append(loss, "Pending "+name)
		}
		if q := member.Question(); q != nil {
			var waiting, candidates []string
			for _, m := range q.Waiting() {
				waiting = append(waiting, m.Name)
			}
			for _, m := range q.Candidates() {
				candidates = append(candidates, m.Name)
			}
			if saved, ok := legacy.Asked[name]; !ok || saved.Text != q.Turn().Reply() ||
				!slices.Equal(waiting, saved.Waiting) || !slices.Equal(candidates, saved.Candidates) {
				loss = append(loss, "Asked "+name)
			}
		}
		var notices []tt.RollbackQuestion
		for _, notice := range writer.next.RollbackQuestions() {
			if notice.Member == name {
				notices = append(notices, notice)
			}
		}
		boxedQuestions := member.BoxedQuestions()
		if len(notices) != len(boxedQuestions) {
			loss = append(loss, "O1 notice count "+name)
			continue
		}
		for i, question := range boxedQuestions {
			var waiting []string
			for _, sender := range question.Waiting() {
				waiting = append(waiting, sender.Name)
			}
			if notice := notices[i]; notice.Reply != question.Turn().Reply() || !slices.Equal(notice.Waiting, waiting) {
				loss = append(loss, "O1 notice text or waiting parties "+name)
			}
			for _, h := range question.Handoffs() {
				if h.From().Label() != "human" && h.Message() != nil &&
					!slices.ContainsFunc(legacy.Opened[name], func(o turnstore.LegacyOpening) bool { return o.By == h.From().Label() }) {
					loss = append(loss, "O1 original opening "+name)
				}
			}
		}
	}
	slices.Sort(loss)
	return loss
}

// The old input has no queued question kind. At the cut, each persisted
// opening, boxed message, and already asked question must still project.
func TestTurnsB1KeepsPersistedObligationsAtSwitch(t *testing.T) {
	// After a worker down (1), with all three obligations present (25),
	// and with only boxed messages present (91).
	seeds := compatibilitySeeds(seedCount, 1, 25, 91)
	var mismatches int
	var sawOpened, sawPending, sawAsked bool
	for _, seed := range seeds {
		random := rand.New(rand.NewSource(seed))
		events := stream(random)
		change := 1 + random.Intn(len(events)-1)
		f := newFixture(t)
		writer := oldEngine()
		for i, e := range events {
			if i == change {
				sawOpened = sawOpened || len(writer.old.Opened) != 0
				sawPending = sawPending || len(writer.old.Pending) != 0
				sawAsked = sawAsked || len(writer.old.Asked) != 0
				loaded := f.switchEngine(t, writer)
				for _, d := range differences(t, writer.json(t, f.projection), loaded.json(t, f.projection)) {
					if d.Key == "opened" || d.Key == "pending" || d.Key == "asked" {
						mismatches++
						logDifference(t, seed, change, events[:i], "B1 obligation at cut", []delta{d})
					}
				}
				writer = loaded
			}
			f.apply(&writer, e, f.advance(t, e))
		}
	}
	t.Logf("completed=%d/%d B1 obligation discrepancies=%d", len(seeds), len(seeds), mismatches)
	if !sawOpened || !sawPending || !sawAsked {
		t.Fatal("the B1 cuts must exercise openings, boxed messages, and asked questions")
	}
	if mismatches != 0 {
		t.Fail()
	}
}

func TestPersistedObligationsResumeAfterSwitch(t *testing.T) {
	for _, direction := range []string{"legacy-to-model", "model-to-legacy"} {
		t.Run(direction, func(t *testing.T) {
			f := newFixture(t)
			watcher := oldEngine()
			if direction == "model-to-legacy" {
				watcher = f.newEngine()
			}
			run := func(events ...event) turnstore.LegacyState {
				for _, e := range events {
					f.apply(&watcher, e, f.advance(t, e))
				}
				var state turnstore.LegacyState
				must(t, json.Unmarshal(watcher.json(t, f.projection), &state))
				return state
			}
			before := run(
				atSecond(1, "tell", "dev", "lead", "request"),
				atSecond(2, "working", "dev", "", ""),
				atSecond(3, "idle", "dev", "", ""),
				atSecond(4, "turn-done", "dev", "", "result"),
				atSecond(5, "working", "spec", "", ""),
				atSecond(6, "boxed tell", "spec", "lead", "boxed"),
				atSecond(7, "tell", "lead", "spec", "awaited"),
			)
			if before.Asked["dev"].Text != "result" || len(before.Pending["spec"]) != 1 ||
				len(before.Opened["lead"]) != 1 {
				t.Fatalf("fixture needs a question, a box and an opening at the cut: %+v", before)
			}
			watcher = f.switchEngine(t, watcher)
			asked := run(atSecond(8, "working", "dev", "", ""), atSecond(9, "answer", "dev", "", "human"))
			if len(asked.Asked) != 0 || asked.Holder != "human" {
				t.Fatalf("answer to the preserved question did not return it outside: %+v", asked)
			}
			delivered := run(atSecond(10, "idle", "dev", "", ""), atSecond(11, "idle", "spec", "", ""))
			if len(delivered.Pending) != 0 || len(delivered.Opened["spec"]) != 1 || delivered.Opened["spec"][0].By != "lead" {
				t.Fatalf("preserved box did not become a delivered opening: %+v", delivered)
			}
			finished := run(atSecond(12, "working", "lead", "", ""), atSecond(13, "turn-done", "lead", "", ""))
			if len(finished.Opened["lead"]) != 0 || finished.Why != "silent" {
				t.Fatalf("preserved opening did not end with the recipient's silent hook: %+v", finished)
			}
		})
	}
}
