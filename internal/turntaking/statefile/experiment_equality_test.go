package statefile_test

import (
	"fmt"
	"math/rand"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	tt "github.com/aq2bq/hergy/internal/turntaking"
)

var equalityMembers = []string{"dev", "lead", "spec"}

func equalityStream(random *rand.Rand) []event {
	var events []event
	at := epoch
	add := func(kind, member, from, reply string) {
		at = at.Add(time.Duration(1+random.Intn(3)) * time.Second)
		events = append(events, event{Kind: kind, Member: member, From: from, Text: reply, At: at, WrittenAt: at})
	}
	run := func(member, hook, reply string) {
		add("working", member, "", "")
		if random.Intn(4) == 0 {
			add("blocked", member, "", "")
		}
		stop := "idle"
		if member == "spec" && random.Intn(2) == 0 {
			stop = "done"
		}
		if random.Intn(2) == 0 {
			add(stop, member, "", "")
			if crossTurnReport21(events[:len(events)-1], events[len(events)-1]) {
				// §9-21: use idle for this reading so the prior agy hook
				// cannot claim the fresh turn's done report.
				events[len(events)-1].Kind = "idle"
			}
			add(hook, member, "", reply)
		} else {
			add(hook, member, "", reply)
			add(stop, member, "", "")
		}
	}
	for range 12 {
		pair := random.Perm(len(equalityMembers))
		from, to := equalityMembers[pair[0]], equalityMembers[pair[1]]
		switch random.Intn(4) {
		case 0:
			run(to, "turn-done", "outside work")
		case 1:
			add("tell", to, from, "request")
			run(to, "turn-done", "")
		case 2:
			add("tell", to, from, "request")
			run(to, "turn-done", "answer text")
			run(to, "answer", []string{"human", "nobody"}[random.Intn(2)])
		case 3:
			add("tell", to, from, "request")
			run(to, "turn-done", "reply for the sender")
			run(to, "answer", from)
			run(from, "turn-done", "")
		}
		if random.Intn(2) == 0 {
			add("pulse", equalityMembers[pair[2]], "", "")
		}
	}
	// An unobserved hook before a fresh working reading within OpenGrace
	// is allowed in the equality lanes. Exercise it with and without a tell.
	add("tell", "dev", "lead", "first request with no hook")
	add("working", "dev", "", "")
	add("idle", "dev", "", "")
	if random.Intn(2) == 0 {
		add("tell", "dev", "spec", "next request")
	}
	run("dev", "turn-done", "reply after the missing hook")
	run("dev", "answer", "human")
	return events
}

// verifyEqualityStream only reads the input sequence. The allowed grammar
// keeps a fixed roster, at most one live handoff or question, and a fresh hook
// for each observed turn. Its decisions cannot depend on an engine's output.
func verifyEqualityStream(events []event) error {
	var from, to, running string
	var question, hooked bool
	var stoppedAt time.Time
	var stopKind string
	last := epoch
	for i, e := range events {
		invalid := func(reason string) error {
			return fmt.Errorf("step %d (%s): %s", i+1, e, reason)
		}
		if !e.At.After(last) || !slices.Contains(equalityMembers, e.Member) {
			return invalid("non-monotonic input or member outside the fixed registered roster")
		}
		last = e.At
		if e.FailDeliveryTo != "" {
			return invalid("§9-5 final delivery failure")
		}
		if !stoppedAt.IsZero() && !hooked && (e.At.Sub(stoppedAt) >= tt.OpenGrace ||
			stopKind == "done" && running == "spec" && e.At.Sub(stoppedAt) >= tt.SignalGrace) {
			return invalid("stop reached grace before its hook (§9-1/2/20)")
		}
		switch e.Kind {
		case "tell":
			if !slices.Contains(equalityMembers, e.From) || e.From == e.Member {
				return invalid("outside or self-tell (§9-6/7/16)")
			}
			handoffAfterMissingHook := running == e.Member && !hooked && !stoppedAt.IsZero() && !question && to == e.Member
			if !handoffAfterMissingHook && (running != "" || to != "") {
				return invalid("tell while a turn or another handoff is already live (§9-4/18)")
			}
			from, to = e.From, e.Member
		case "working":
			succeedingWorking := running == e.Member && !hooked && !stoppedAt.IsZero() && !question
			if running != "" && !succeedingWorking || to != "" && to != e.Member {
				return invalid("overlapping turns or unobserved predecessor (§9-9/18)")
			}
			running, hooked = e.Member, false
			stoppedAt, stopKind = time.Time{}, ""
		case "blocked":
			if running != e.Member || hooked || !stoppedAt.IsZero() {
				return invalid("blocked outside the observed working interval")
			}
		case "idle", "done":
			if e.Kind == "done" && crossTurnReport21(events[:i], e) && i+1 < len(events) &&
				events[i+1].Member == e.Member && (events[i+1].Kind == "turn-done" || events[i+1].Kind == "answer") {
				return invalid("§9-21 an earlier agy hook can claim the new turn's done")
			}
			if running != e.Member || !stoppedAt.IsZero() || e.Kind == "done" && e.Member != "spec" {
				return invalid("stop without a new working reading or done on a non-agy member")
			}
			if hooked {
				running = ""
			} else {
				stoppedAt, stopKind = e.At, e.Kind
			}
		case "turn-done", "answer":
			if !e.WrittenAt.Equal(e.At) || hooked || running != e.Member {
				return invalid("late, duplicate, or unowned hook (§9-2/19)")
			}
			if (e.Kind == "answer") != question {
				return invalid("answer must resolve the one outstanding question")
			}
			hooked = true
			if !stoppedAt.IsZero() {
				running, stoppedAt, stopKind = "", time.Time{}, ""
			}
			if question {
				switch e.Text {
				case "human", "nobody":
					from, to = "", ""
				case from:
					from, to = to, from
				default:
					return invalid("answer must name the waiting sender or outside")
				}
				question = false
			} else if to == e.Member {
				if e.Text == "" {
					from, to = "", ""
				} else {
					question = true
				}
			}
		case "pulse":
		default:
			// Recovery, queued tells, rehire, exit, and delayed hook all
			// require a different grammar. Reject any new event by default.
			return invalid("event outside the equality grammar")
		}
	}
	if running != "" || to != "" || question {
		return fmt.Errorf("sequence ends with an unfinished turn, handoff, or question")
	}
	return nil
}

// crossTurnReport21 uses the observed order only. It requires a hook, a
// separate working transition, and that turn's done within SignalGrace.
func crossTurnReport21(history []event, report event) bool {
	if report.Kind != "done" || harness(report.Member) != "agy" {
		return false
	}
	laterStart := false
	for _, e := range slices.Backward(history) {

		if e.Member != report.Member {
			continue
		}
		switch e.Kind {
		case "working":
			laterStart = true
		case "done":
			return false
		case "turn-done", "answer":
			return laterStart && report.At.Sub(e.At) <= tt.SignalGrace
		}
	}
	return false
}

func TestEqualityVerifierRejectsSection9Inputs(t *testing.T) {
	tell := event{Kind: "tell", Member: "dev", From: "lead", At: epoch.Add(time.Second)}
	start := event{Kind: "working", Member: "dev", At: epoch.Add(2 * time.Second)}
	stop := event{Kind: "idle", Member: "dev", At: epoch.Add(3 * time.Second)}
	for name, events := range map[string][]event{
		"expired stop":       {tell, start, stop, {Kind: "pulse", Member: "dev", At: stop.At.Add(tt.OpenGrace)}},
		"queued tell":        {{Kind: "boxed tell", Member: "dev", From: "lead", At: tell.At}},
		"tell while working": {start, {Kind: "tell", Member: "dev", From: "lead", At: stop.At}},
		"delivery failure":   {{Kind: "pulse", Member: "dev", At: start.At, FailDeliveryTo: "dev"}},
		"unregistered pane":  {{Kind: "tell", Member: "dev", From: "unknown", At: tell.At}},
		"rehire":             {{Kind: "hire", Member: "dev", From: "lead", At: tell.At}},
		"late hook":          {tell, start, stop, {Kind: "turn-done", Member: "dev", At: stop.At.Add(time.Second), WrittenAt: stop.At}},
	} {
		t.Run(name, func(t *testing.T) {
			if err := verifyEqualityStream(events); err == nil {
				t.Fatal("accepted an out-of-scope sequence")
			}
		})
	}
}

func TestTurnsEqualityWithoutSection9(t *testing.T) {
	// Seeds 1, 2, 7, 125, and 203 exposed started, holder, or agy
	// report mismatches during the compatibility experiment. Seed 61 cuts
	// while a question is open and starts a fresh request after a missing hook.
	seeds := []int64{1, 2, 7, 61, 125, 203}
	if os.Getenv("HERGY_NIGHTLY") == "1" {
		seeds = make([]int64, seedCount)
		for i := range seeds {
			seeds[i] = int64(i + 1)
		}
	}
	for _, mode := range []string{"model-throughout", "legacy-to-model", "model-to-legacy"} {
		t.Run(mode, func(t *testing.T) {
			kinds := make(map[string]int)
			var equal, executed, compared, cutEqual, switched, firstBefore, firstAt, firstAfter int
			for _, seed := range seeds {
				random := rand.New(rand.NewSource(seed))
				events := equalityStream(random)
				if err := verifyEqualityStream(events); err != nil {
					t.Fatalf("seed=%d: generator violates the equality grammar: %v", seed, err)
				}
				cut := 1 + random.Intn(len(events)-1)
				f := newFixture(t)
				main, trial := oldEngine(), f.newEngine()
				if mode == "legacy-to-model" {
					trial = oldEngine()
				}
				var first bool
				record := func(i int, atCut bool, deltas []delta) {
					if len(deltas) == 0 || first {
						return
					}
					first = true
					var phase string
					history := events[:i+1]
					switch {
					case mode == "model-throughout":
						phase = "throughout"
					case atCut:
						phase = "reload"
						history = events[:i]
						firstAt++
					case i < cut:
						phase = "before switch"
						firstBefore++
					default:
						phase = "after switch"
						firstAfter++
					}
					var recent, keys []string
					for _, e := range history[max(0, len(history)-3):] {
						recent = append(recent, e.Kind)
					}
					for _, d := range deltas {
						keys = append(keys, d.Key)
					}
					kind := phase + " " + strings.Join(recent, " → ") + " [" + strings.Join(keys, ",") + "]"
					kinds[kind]++
					if kinds[kind] == 1 {
						logDifference(t, seed, cut, history, kind, deltas)
						if trial.next != nil {
							if member := trial.next.Member(f.refs[events[i].Member].Member); member != nil {
								reading := member.Agent().ReadingState()
								if reading.Current != nil {
									t.Logf("model %s current start=%v at %.0fs", member.Name, reading.Current.Start(),
										reading.Current.StartedAt().Sub(epoch).Seconds())
								}
								t.Logf("model %s waiting stop=%t",
									member.Name, reading.PendingStop != nil)
							}
						}
					}
				}
				for i, e := range events {
					if mode != "model-throughout" && i == cut {
						trial = f.switchEngine(t, trial)
						switched++
						deltas := differences(t, main.json(t, f.projection), trial.json(t, f.projection))
						if len(deltas) == 0 {
							cutEqual++
						}
						record(i, true, deltas)
					}
					step := f.advance(t, e)
					if e.Kind == "tell" && !step.origin.Valid() ||
						(e.Kind == "turn-done" || e.Kind == "answer") && !step.signal.Valid() {
						t.Fatalf("seed=%d: fixture refused a verified input: %s", seed, e)
					}
					f.apply(&main, e, step)
					f.apply(&trial, e, step)
					// Finish all cuts even if a mismatch was already reported.
					// No later delta from that sequence is counted.
					executed++
					if !first {
						compared++
						record(i, false, differences(t, main.json(t, f.projection), trial.json(t, f.projection)))
					}
				}
				if !first {
					equal++
				}
			}
			t.Logf("seeds=%d executed=%d compared=%d equal=%d differences=%d equal at cut=%d/%d first before/at/after=%d/%d/%d types=%v",
				len(seeds), executed, compared, equal, len(seeds)-equal, cutEqual, switched, firstBefore, firstAt, firstAfter, kinds)
			if equal != len(seeds) {
				t.Fail()
			}
		})
	}
}
