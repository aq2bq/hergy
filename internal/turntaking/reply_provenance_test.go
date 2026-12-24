package turntaking

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

type replyEvent struct {
	Kind, Member, From, Text string
	At, WrittenAt            time.Time
}

func (e replyEvent) String() string {
	return fmt.Sprintf("%s %s from=%s text=%q read=%v written=%v",
		e.Kind, e.Member, e.From, e.Text, e.At.Sub(at), e.WrittenAt.Sub(at))
}

func replyAtSecond(second int, kind, member, from, text string) replyEvent {
	when := at.Add(time.Duration(second) * time.Second)
	return replyEvent{Kind: kind, Member: member, From: from, Text: text, At: when, WrittenAt: when}
}

type plannedTurn struct {
	events []replyEvent
	hook   replyEvent
}

func plannedReplies(seed int64, reorder bool) []plannedTurn {
	random := rand.New(rand.NewSource(seed))
	plan := make([]plannedTurn, 3+random.Intn(7))
	seconds := 1
	for i := range plan {
		from := []string{"lead", "spec"}[random.Intn(2)]
		request := fmt.Sprintf("request-%d", i)
		reply := fmt.Sprintf("reply-%d", i)
		plan[i].events = []replyEvent{
			replyAtSecond(seconds, "tell", "dev", from, request),
			replyAtSecond(seconds+1, "working", "dev", "", ""),
			replyAtSecond(seconds+4, "idle", "dev", "", ""),
		}
		if random.Intn(6) != 0 || i == len(plan)-1 {
			plan[i].hook = replyAtSecond(seconds+4, "delayed turn-done", "dev", "", reply)
		}
		seconds += 5 + random.Intn(4)
	}
	// Schedule all prior hooks after the last request has actually started.
	// An explicit question could otherwise change a planned request turn
	// into an answer turn before that request has entered execution.
	lastTurn := plan[len(plan)-1].events
	reads := lastTurn[1].At
	if random.Intn(2) == 0 {
		reads = lastTurn[2].At
	}
	for i := range plan {
		if plan[i].hook.At.IsZero() {
			continue
		}
		if plan[i].hook.WrittenAt.After(reads) {
			reads = plan[i].hook.WrittenAt
		}
		reads = reads.Add(100 * time.Millisecond)
		plan[i].hook.At = reads
	}
	// For the reordered run, deliver some early hooks after later ones.
	if reorder {
		for i := 0; i+1 < len(plan); i++ {
			a, b := &plan[i].hook, &plan[i+1].hook
			if !a.At.IsZero() && !b.At.IsZero() && random.Intn(3) == 0 {
				a.At = b.At.Add(100 * time.Millisecond)
			}
		}
	}
	return plan
}

func TestReplyProvenanceInGeneratedTurns(t *testing.T) {
	for _, mode := range []string{"written-order", "reordered"} {
		t.Run(mode, func(t *testing.T) {
			const runs = 400
			checked, misplaced, alreadyAsked := 0, 0, 0
			for seed := int64(1); seed <= runs; seed++ {
				plan := plannedReplies(seed, mode == "reordered")
				events := replyTrace(plan)
				r := newRing()
				dev := r.dev
				reading := PaneReading{Agent: dev.Agent().Ref(), Readiness: Idle}
				var seenTurns []Turn
				byRequest := map[string]Handoff{}
				earlierQuestion := map[string]string{}
				for _, e := range events {
					if e.Kind == "delayed turn-done" {
						if q := dev.Question(); q != nil {
							for _, h := range q.Handoffs() {
								if h.Message() != nil && q.Turn().Reply() != e.Text {
									earlierQuestion[h.Message().Text()+"|"+e.Text] = q.Turn().Reply()
								}
							}
						}
					}
					before := len(r.Handoffs())
					input := PaneReadings{At: e.At, Before: []PaneReading{reading}}
					var hook staffing.AcceptedTurnDone
					switch e.Kind {
					case "tell":
						r.recordTell(r.NamedMember(e.From).Party(), dev.Party(), e.Text, e.At, false)
					case "working":
						reading.Readiness = Working
					case "idle":
						reading.Readiness = Idle
					case "delayed turn-done", "answer":
						hook = acceptedHook(t, dev.Agent(), e.WrittenAt, e.Text)
						input.Signals = []staffing.AcceptedTurnDone{hook}
					}
					input.Now = []PaneReading{reading}
					r.ReadPanes(input)
					handoffs := r.Team.Handoffs()
					if e.Kind == "tell" {
						if len(handoffs) != before+1 || handoffs[before].From().Label() != e.From ||
							handoffs[before].To() != dev.Party() {
							t.Fatalf("seed=%d tell did not create a single handoff: %s", seed, e)
						}
						byRequest[e.Text] = handoffs[before]
					}
					if hook.Valid() {
						if _, kept := r.Team.HookReply(hook); !kept {
							t.Fatalf("seed=%d accepted hook text was lost: %s", seed, e)
						}
					}
					for _, h := range handoffs {
						if h.From() == h.To() || !slices.Contains([]string{"lead", "spec", "dev"}, h.From().Label()) ||
							!slices.Contains([]string{"lead", "spec", "dev"}, h.To().Label()) {
							t.Fatalf("seed=%d handoff outside the fixed roster or to itself: %s", seed, e)
						}
					}
					if current := dev.Agent().CurrentTurn(); current != nil && !slices.Contains(seenTurns, current) {
						seenTurns = append(seenTurns, current)
					}
					open := 0
					for _, turn := range seenTurns {
						if turn.State() == TurnOpen {
							open++
						}
					}
					if open > 1 {
						t.Fatalf("seed=%d an invocation has multiple open turns: %s", seed, e)
					}
				}
				if len(dev.Box()) == 0 && dev.Question() == nil && len(dev.BoxedQuestions()) == 0 {
					for _, h := range r.Team.Handoffs() {
						if h.To() == dev.Party() && h.State() == Awaiting {
							t.Fatalf("seed=%d handoff stayed open after the final idle grace", seed)
						}
					}
				}
				for _, p := range plan {
					if p.hook.At.IsZero() {
						continue
					}
					checked++
					request := p.events[0].Text
					h := byRequest[request]
					if h.Turn() != nil && h.Turn().Reply() == p.hook.Text {
						continue
					}
					misplaced++
					actual := "(no turn)"
					if turn := h.Turn(); turn != nil {
						actual = turn.Reply()
					}
					askedBefore := earlierQuestion[request+"|"+p.hook.Text] == actual && actual != ""
					if askedBefore {
						alreadyAsked++
					}
					t.Logf("seed=%d %s expected %q got %q already asked=%t; %s",
						seed, request, p.hook.Text, actual, askedBefore, summarizeTrace(events))
				}
			}
			t.Logf("seeds=%d expected replies=%d mismatched=%d already asked=%d", runs, checked, misplaced, alreadyAsked)
			if misplaced != alreadyAsked || mode == "written-order" && misplaced != 0 {
				t.Fail()
			}
		})
	}
}

// The reply oracle is authored before the Team sees any input. No question
// reading from the Team is consulted to decide what a hook's text means.
func replyTrace(plan []plannedTurn) []replyEvent {
	var events []replyEvent
	for _, p := range plan {
		events = append(events, p.events...)
		if !p.hook.At.IsZero() {
			events = append(events, p.hook)
		}
	}
	slices.SortStableFunc(events, func(a, b replyEvent) int { return a.At.Compare(b.At) })
	after := events[len(events)-1].At
	add := func(kind, text string, delay time.Duration) {
		after = after.Add(delay)
		events = append(events, replyEvent{Kind: kind, Member: "dev", Text: text, At: after, WrittenAt: after})
	}
	// There can be at most one question per planned reply. Supply independent
	// outside answers after all the request turns have had their hooks read.
	for range plan {
		add("working", "", time.Second)
		add("answer", "human", time.Second)
		add("idle", "", time.Second)
	}
	add("pulse", "", 2*OpenGrace)
	return events
}

func summarizeTrace(events []replyEvent) string {
	var trace []string
	for _, e := range events {
		trace = append(trace, e.String())
	}
	return strings.Join(trace, " / ")
}
