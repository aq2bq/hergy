package turntaking

import (
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
)

var at = time.Date(2026, 11, 6, 21, 20, 0, 0, time.UTC)

type ring struct {
	*Instance
	lead, spec, dev *Member
}

func newRing() ring {
	r := ring{Instance: NewInstance("ring")}
	r.lead, r.spec, r.dev = r.AddMember("lead"), r.AddMember("spec"), r.AddMember("dev")
	r.HandsTheTurnTo(FromOutside(Human), r.lead.Party())
	r.HandsTheTurnTo(r.lead.Party(), FromOutside(Human))
	r.HandsTheTurnTo(r.lead.Party(), r.spec.Party())
	r.HandsTheTurnTo(r.spec.Party(), r.lead.Party())
	r.HandsTheTurnTo(r.dev.Party(), r.spec.Party())
	r.HandsTheTurnTo(r.spec.Party(), r.dev.Party())
	return r
}

func (r ring) AddMember(name string) *Member {
	return r.fixtureMember(name, staffing.HireRef{})
}

func (r ring) fixtureMember(name string, hire staffing.HireRef) *Member {
	ref := staffing.MemberRef{Launch: r.launch, Name: name, Hire: hire}
	member := r.addMember(ref, name)
	if member != nil {
		r.placeAgent(member, staffing.AgentRef{Member: ref, ID: "start", Pane: staffing.PaneRef(name)})
	}
	return member
}

func (r ring) Hire(hirer *Member, name string, number int) *Member {
	hire := hireReference(name, number)
	worker := r.fixtureMember(name, hire)
	if worker != nil {
		r.hireEdge(hirer.Ref(), worker.Ref(), hire)
	}
	return worker
}

func hireReference(name string, number int) staffing.HireRef {
	return staffing.HireRef{Name: name, At: at.Add(time.Duration(number) * time.Second)}
}

func (r ring) HandsTheTurnTo(from, to Party) {
	var defined []Edge
	for _, edge := range r.edges {
		if edge.Kind == DefinedEdge {
			defined = append(defined, *edge)
		}
	}
	r.SetDefinedEdges(append(defined, Edge{From: from, To: to}))
}

func (r ring) Roster(at time.Time, members ...*Member) bool {
	return r.retainParticipations(at, members...)
}

func (r ring) AgentReplaced(member *Member) *Agent {
	ref := member.Agent().ref
	ref.ID += "-replacement"
	return r.placeAgent(member, ref)
}

func (r ring) recordTell(from, to Party, text string, at time.Time, recovering bool) *tell {
	var decision recovery.RecipientDisposition
	if recovering {
		var ref staffing.AgentRef
		if to.member != nil && to.member.agent != nil {
			ref = to.member.agent.ref
		}
		decision = recovery.RestoreHeldTell(ref)
	}
	return r.Instance.recordTell(from, to, text, at, decision)
}

func (r ring) tell(from, to *Member, when time.Time) *tell {
	return r.recordTell(from.Party(), to.Party(), "tell", when, false)
}

func (r ring) start(m *Member, when time.Time) *turn {
	turn, _ := r.workingStarted(m.Agent(), when, false)
	return turn
}

func (r ring) turnDone(a *Agent, when time.Time, source, reply string, stop *ObservedStop, match bool) (*turnResult, bool) {
	return r.finishTurnDoneRead(a, when, source, reply, stop, match, when)
}

func (r ring) stop(m *Member, seq int, when time.Time, reply string) *turnResult {
	a := m.Agent()
	a.ReadStatus(Done, when)
	stop := ObservedStop{Seq: seq, SeenAt: when.Add(-SignalGrace)}
	r.observeStop(a, stop)
	return r.checkStop(a, stop, when, reply)
}

func (r ring) checkStop(a *Agent, stop ObservedStop, when time.Time, reply string) *turnResult {
	return r.checkStopReading(a, stop, when, func() string { return reply })
}

func (r ring) askDev() *question {
	r.tell(r.lead, r.dev, at)
	r.start(r.dev, at.Add(time.Second))
	return r.stop(r.dev, 3, at.Add(time.Minute), "結果").Outcome.(askedOutcome).Question
}

func requireResult[T turnOutcome](t *testing.T, got *turnResult) (*turnResult, T) {
	t.Helper()
	var want T
	if got == nil {
		t.Fatalf("want result %T, got nil", want)
	}
	outcome, ok := got.Outcome.(T)
	if !ok {
		t.Fatalf("want result %T, got %+v", want, got)
	}
	return got, outcome
}

func requireOutcome[T TurnOutcome](t *testing.T, got *TurnResult) T {
	t.Helper()
	var want T
	if got == nil {
		t.Fatalf("want outcome %T, got nil", want)
	}
	outcome, ok := got.Outcome.(T)
	if !ok {
		t.Fatalf("want outcome %T, got %+v", want, got)
	}
	return outcome
}

func requireDisplay(t *testing.T, teamInstance *Instance, holder, from string, why OutsideReason) {
	t.Helper()
	d := teamInstance.DisplayTurn()
	if d.Holder.Label() != holder || d.From.Label() != from || d.Why != why {
		t.Fatalf("display = %s from %s (%s), want %s from %s (%s)", d.Holder.Label(), d.From.Label(), d.Why, holder, from, why)
	}
}

func requireWaits(t *testing.T, teamInstance *Instance, want ...string) {
	t.Helper()
	if got := teamInstance.Awaiting(); !slices.Equal(got, want) {
		t.Fatalf("awaiting = %v, want %v", got, want)
	}
}

func TestCandidatesFollowWaitingThenEdgesThenHire(t *testing.T) {
	r := newRing()
	worker := r.Hire(r.spec, "scroll", 1)
	for _, c := range []struct {
		member        *Member
		waiting, want []Party
	}{
		{r.spec, []Party{r.dev.Party()}, []Party{r.dev.Party(), r.lead.Party()}},
		{r.lead, nil, []Party{r.spec.Party()}},
		{worker, nil, []Party{r.spec.Party()}},
		{r.AddMember("a"), nil, nil},
	} {
		if got := r.Candidates(c.member, c.waiting); !slices.Equal(got, c.want) {
			t.Errorf("candidates for %s = %v, want %v", c.member.Name, got, c.want)
		}
	}
}

func TestQuestionReadsOneCandidateOutsideOrNobody(t *testing.T) {
	r := newRing()
	r.spec.SetAnswerName("t-spec")
	q := question{candidates: []Party{r.lead.Party(), r.spec.Party()}}
	cases := map[string]Party{
		"lead": r.lead.Party(), "lead に渡します。": r.lead.Party(), "t-spec": r.spec.Party(),
		"人間": FromOutside(Human), "human": FromOutside(Human), "外側へ。": FromOutside(Human),
		"誰にも": NoOne(), "nobody": NoOne(),
		"lead ではなく spec": {}, "leader に": {}, "": {},
		"渡し先は spec です。lead は待たなくてよい":                           {},
		"hergy より: 次の 1 語だけで答えてください: lead／spec／人間／誰にも\n\nlead": r.lead.Party(),
	}
	for text, want := range cases {
		if got := readAnswer(text, q.choices()); got != want {
			t.Errorf("%q: got %+v, want %+v", text, got, want)
		}
	}
}

func TestOutsideTurnsRestIndependently(t *testing.T) {
	r := newRing()
	members := []*Member{r.lead, r.spec, r.dev}
	for _, m := range members {
		turn, show := r.workingStarted(m.Agent(), at, false)
		if !show || turn.start != OutsideStartInference {
			t.Fatalf("%s did not start outside", m.Name)
		}
	}
	for _, m := range members {
		requireResult[restedOutcome](t, r.stop(m, 3, at.Add(time.Minute), "spec に渡す"))
		if m.question != nil || len(m.box) != 0 {
			t.Fatal("outside created a question or a message")
		}
	}
	requireDisplay(t, r.Instance, "human", "dev", "")
	r.recordTell(FromOutside(Human), r.dev.Party(), "outside", at.Add(2*time.Minute), false)
	turn, show := r.workingStarted(r.dev.Agent(), at.Add(3*time.Minute), false)
	if show || turn.start != Recorded {
		t.Fatal("outside tell displayed as typing")
	}
	got, _ := requireResult[restedOutcome](t, r.stop(r.dev, 5, at.Add(4*time.Minute), "了解"))
	if got.Turn.agent.member != r.dev {
		t.Fatal("wrong turn rested")
	}
}

func TestTellPassesTheTurnWithoutReplyingToItsSender(t *testing.T) {
	r := newRing()
	in := r.tell(r.lead, r.dev, at)
	if in.from != r.lead.Party() || in.to != r.dev.Party() || in.handoff.state != Awaiting {
		t.Fatalf("tell = %+v", in)
	}
	requireDisplay(t, r.Instance, "dev", "lead", "")
	requireWaits(t, r.Instance, "lead → dev")
	turn := r.start(r.dev, at.Add(time.Second))
	r.tell(r.dev, r.spec, at.Add(time.Minute))
	r.start(r.spec, at.Add(time.Minute))
	got, _ := requireResult[passedOutcome](t, r.stop(r.dev, 3, at.Add(2*time.Minute), "spec に渡した"))
	if got.Turn != turn || in.handoff.state != Passed || r.dev.question != nil {
		t.Fatal("handoff was not consumed by the sender's turn")
	}
	requireDisplay(t, r.Instance, "spec", "dev", "")
	requireWaits(t, r.Instance, "dev → spec")
}

func TestQuestionHandsTheOriginalReplyAsAnswered(t *testing.T) {
	r := newRing()
	h := r.tell(r.lead, r.dev, at).handoff
	r.start(r.dev, at.Add(time.Second))
	_, asked := requireResult[askedOutcome](t, r.stop(r.dev, 3, at.Add(time.Minute), "d6465cd を積んだ。"))
	q := asked.Question
	if q != r.dev.question || q.turn.reply != "d6465cd を積んだ。" || q.turn.end.Route != LateStopInference || q.turn.end.Stop.Seq != 3 ||
		!slices.Equal(asked.Waiting, []Party{r.lead.Party()}) || !slices.Equal(q.candidates, []Party{r.lead.Party(), r.spec.Party()}) {
		t.Fatalf("question = %+v, result = %+v", q, asked)
	}
	if h.state != Asked {
		t.Fatal("handoff did not enter Asked")
	}
	requireWaits(t, r.Instance)
	answering, show := r.workingStarted(r.dev.Agent(), at.Add(2*time.Minute), false)
	if show || answering.answering != q {
		t.Fatal("question answer looked like outside input")
	}
	_, delivered := requireResult[answerDeliveredOutcome](t, r.stop(r.dev, 5, at.Add(3*time.Minute), "lead"))
	if msg := delivered.Delivery.messages[0]; msg.text != q.turn.reply || msg.to != r.lead.Party() || msg.from != r.dev.Party() {
		t.Fatalf("message = %+v", msg)
	}
	if h.state != Passed || r.dev.question != nil || delivered.Delivery.handoffs[0].From() != r.dev.Party() {
		t.Fatal("question did not pass the old turn and hand off the new one")
	}
	requireDisplay(t, r.Instance, "lead", "dev", "")
	r.start(r.lead, at.Add(4*time.Minute))
	_, asked = requireResult[askedOutcome](t, r.stop(r.lead, 7, at.Add(5*time.Minute), "通った。次は段 2。"))
	if asked.Question.turn.agent.member != r.lead || !slices.Equal(asked.Waiting, []Party{r.dev.Party()}) {
		t.Fatal("delivered answer did not open lead's next turn")
	}
}

func TestQuestionDeliveryWaitsForAWorkingRecipient(t *testing.T) {
	r := newRing()
	question := r.askDev().view()
	r.start(r.spec, at.Add(time.Minute))
	r.start(r.dev, at.Add(2*time.Minute))
	result, _ := requireResult[answerBoxedOutcome](t, r.stop(r.dev, 5, at.Add(3*time.Minute), "spec へ"))
	boxed := requireOutcome[AnswerBoxedOutcome](t, result.view())
	box := r.spec.box
	if len(box) != 1 || box[0].to != r.spec.Party() || box[0].text != "結果" {
		t.Fatalf("box = %+v", box)
	}
	if boxed.Question != question || boxed.Message != box[0].view() {
		t.Fatalf("boxed answer = %+v, want the original question and the queued message", result)
	}
	spec, _ := requireResult[restedOutcome](t, r.stop(r.spec, 6, at.Add(4*time.Minute), "照合した"))
	out := r.drainBox(r.spec, at.Add(4*time.Minute))
	if spec.Turn.agent.member != r.spec || out == nil || out.messages[0] != box[0] || out.handoffs[0].From() != r.dev.Party() ||
		out.handoffs[0].To() != r.spec.Party() || len(r.spec.box) != 0 {
		t.Fatalf("box delivery = %+v", out)
	}
	requireWaits(t, r.Instance, "dev → spec")
}

func TestQuestionReturnsOutsideWithReasonAndText(t *testing.T) {
	for _, tc := range []struct {
		answer string
		why    OutsideReason
		text   bool
	}{
		{"人間", "", true}, {"誰にも", Nobody, false}, {"lead か spec", Unclear, true}, {"", Unclear, true},
	} {
		t.Run(tc.answer, func(t *testing.T) {
			r := newRing()
			r.askDev()
			r.start(r.dev, at.Add(2*time.Minute))
			got, outside := requireResult[returnedToOutsideOutcome](t, r.stop(r.dev, 5, at.Add(3*time.Minute), tc.answer))
			if outside.Why != tc.why || got.Turn.end.Route != LateStopInference || (len(got.Text) > 0) != tc.text || r.dev.question != nil {
				t.Fatalf("result = %+v", got)
			}
			requireDisplay(t, r.Instance, "human", "dev", tc.why)
		})
	}
}

func TestSilentHandoffReturnsOutsideWithoutQuestion(t *testing.T) {
	r := newRing()
	r.tell(r.lead, r.dev, at)
	r.start(r.dev, at.Add(time.Second))
	_, got := requireResult[returnedToOutsideOutcome](t, r.stop(r.dev, 2, at.Add(time.Minute), ""))
	if got.Why != Silent || !slices.Equal(got.Waiting, []Party{r.lead.Party()}) || r.dev.question != nil {
		t.Fatalf("result = %+v", got)
	}
	requireDisplay(t, r.Instance, "human", "dev", Silent)
}

func TestTellWhileWorkingBelongsToNextTurn(t *testing.T) {
	r := newRing()
	first := r.start(r.dev, at)
	h := r.tell(r.lead, r.dev, at.Add(30*time.Second)).handoff
	requireResult[restedOutcome](t, r.stop(r.dev, 3, at.Add(time.Minute), "人への答え"))
	if h.turn != nil || h.state != Awaiting {
		t.Fatal("first turn consumed tell")
	}
	next := r.start(r.dev, at.Add(2*time.Minute))
	if h.turn != next || first == next {
		t.Fatal("tell wasn't attached to the next turn")
	}
	_, got := requireResult[askedOutcome](t, r.stop(r.dev, 5, at.Add(3*time.Minute), "lead への答え"))
	if !slices.Equal(got.Waiting, []Party{r.lead.Party()}) {
		t.Fatalf("waiting = %v", got.Waiting)
	}
}

func TestOutsideTellDoesNotEraseMemberHandoff(t *testing.T) {
	r := newRing()
	r.tell(r.lead, r.dev, at)
	r.recordTell(FromOutside(Human), r.dev.Party(), "outside", at.Add(time.Second), false)
	r.start(r.dev, at.Add(2*time.Second))
	_, got := requireResult[askedOutcome](t, r.stop(r.dev, 3, at.Add(time.Minute), "人へ: はい。lead へ: 結果はこれ"))
	if !slices.Equal(got.Waiting, []Party{r.lead.Party()}) {
		t.Fatal("outside tell erased lead's handoff")
	}
}

func TestUnopenedWorkerTurnUsesHireEdge(t *testing.T) {
	r := newRing()
	worker := r.Hire(r.spec, "scroll", 1)
	_, got := requireResult[askedOutcome](t, r.stop(worker, 3, at, "⑦ を push した"))
	if got.Question.turn.agent.member != worker || got.Waiting[0] != r.spec.Party() || got.Question.candidates[0] != r.spec.Party() ||
		got.Question.handoffs[0].edge != worker.hire {
		t.Fatalf("result = %+v", got)
	}
}

func TestWaitingForPermissionKeepsTheTurn(t *testing.T) {
	r := newRing()
	r.tell(r.spec, r.dev, at)
	turn := r.start(r.dev, at)
	r.dev.Agent().ReadStatus(WaitingForPermission, at)
	if r.dev.Agent().current != turn || r.dev.question != nil || turn.end != nil {
		t.Fatal("waiting for permission was treated as completion")
	}
	requireDisplay(t, r.Instance, "dev", "spec", "")
	requireWaits(t, r.Instance, "spec → dev")
}

func TestObservedOutsideStartHasTheLegacyHumanLabel(t *testing.T) {
	r := newRing()
	r.stop(r.lead, 2, at.Add(-time.Second), "")
	turn, show := r.workingStarted(r.lead.Agent(), at, false)
	if !show || turn.start != OutsideStartInference || !turn.startedAt.Equal(at) {
		t.Fatalf("turn = %+v", turn)
	}
	requireDisplay(t, r.Instance, "lead", "human", "")
}

func TestFoldedTellAsksAfterOpenGrace(t *testing.T) {
	for _, startsNext := range []bool{false, true} {
		r := newRing()
		r.start(r.spec, at)
		h := r.tell(r.lead, r.spec, at.Add(time.Minute)).handoff
		endedAt := at.Add(3 * time.Minute)
		got, _ := requireResult[restedOutcome](t, r.stop(r.spec, 3, endedAt, "起動しました。\nping"))
		if h.acceptedDuring != got.Turn || h.state != Awaiting {
			t.Fatal("rest or next handoff missing")
		}
		if startsNext {
			next, show := r.workingStarted(r.spec.Agent(), endedAt.Add(time.Second), false)
			if show || h.turn != next || r.spec.question != nil {
				t.Fatal("new turn didn't take the handoff")
			}
			continue
		}
		if early := r.settleHandoffs(r.spec.Agent(), endedAt.Add(OpenGrace-time.Second)); early != nil {
			t.Fatalf("asked too early: %+v", early)
		}
		folded, asked := requireResult[askedOutcome](t, r.settleHandoffs(r.spec.Agent(), endedAt.Add(OpenGrace)))
		if folded.Turn != got.Turn || asked.Question.turn.reply != "起動しました。\nping" ||
			!slices.Equal(asked.Waiting, []Party{r.lead.Party()}) || h.turn != got.Turn {
			t.Fatalf("folded tell = %+v", folded)
		}
	}
}

func TestTellOutsideMarksAnInternalTurnWithoutQuestion(t *testing.T) {
	r := newRing()
	h := r.tell(r.lead, r.dev, at).handoff
	r.start(r.dev, at.Add(time.Second))
	tell := r.recordTell(r.dev.Party(), FromOutside(Human), "", at.Add(30*time.Second), false)
	if tell.from != r.dev.Party() || tell.to != FromOutside(Human) || tell.message != nil || tell.handoff.state != ReturnedToOutside {
		t.Fatalf("tell = %+v", tell)
	}
	requireDisplay(t, r.Instance, "dev", "lead", "")
	_, got := requireResult[returnedToOutsideOutcome](t, r.stop(r.dev, 3, at.Add(time.Minute), "人への報告"))
	if got.Why != "" || !slices.Equal(got.Waiting, []Party{r.lead.Party()}) || r.dev.question != nil || h.state != ReturnedToOutside {
		t.Fatalf("result = %+v", got)
	}
	requireWaits(t, r.Instance)
	requireDisplay(t, r.Instance, "human", "dev", "")
}

func TestTellOutsideInAnOutsideTurnStillRests(t *testing.T) {
	r := newRing()
	r.start(r.dev, at)
	r.recordTell(r.dev.Party(), FromOutside(Human), "", at.Add(time.Second), false)
	got, _ := requireResult[restedOutcome](t, r.stop(r.dev, 3, at.Add(time.Minute), "人への答え"))
	if (got.Turn.end == nil || got.Turn.end.Route == UnseenEndInference) || r.dev.Agent().current != nil {
		t.Fatal("outside turn left a question or awaiting fold")
	}
	requireDisplay(t, r.Instance, "human", "dev", "")
}

func TestTellOutsideAnswersTheQuestion(t *testing.T) {
	r := newRing()
	q := r.askDev()
	r.start(r.dev, at.Add(2*time.Minute))
	r.recordTell(r.dev.Party(), FromOutside(Human), "", at.Add(2*time.Minute+time.Second), false)
	_, got := requireResult[returnedToOutsideOutcome](t, r.stop(r.dev, 5, at.Add(3*time.Minute), "人間に渡した"))
	if got.Why != "" || q.state != QuestionAnswered || !slices.Equal(got.Waiting, []Party{r.lead.Party()}) || r.dev.question != nil {
		t.Fatalf("result = %+v", got)
	}
	requireWaits(t, r.Instance)
	requireDisplay(t, r.Instance, "human", "dev", "")
}

func TestOutsideAnswerWords(t *testing.T) {
	for _, word := range []string{"人間", "human", "Human", " 外側 ", "outside"} {
		if !NamesOutside(word) {
			t.Errorf("%q should name the outside", word)
		}
	}
	for _, word := range []string{"lead", "humans", "", "誰にも"} {
		if NamesOutside(word) {
			t.Errorf("%q should not name the outside", word)
		}
	}
}

func TestRecoveringTellWaitsAndRetriesOnlyAfterRefusal(t *testing.T) {
	r := newRing()
	tell := r.recordTell(r.lead.Party(), r.dev.Party(), "body sent while recovering", at, true)
	if tell.handoff == nil || tell.handoff.state != Awaiting || len(r.dev.box) != 1 {
		t.Fatal("queued tell already created a handoff")
	}
	requireWaits(t, r.Instance)
	r.dev.Agent().ReadStatus(Idle, at)
	out := r.drainBox(r.dev, at.Add(time.Second))
	if out == nil || len(out.messages) != 1 || out.messages[0].text != tell.message.text {
		t.Fatalf("delivery = %+v", out)
	}
	r.RequeueDelivery(out.view())
	requireWaits(t, r.Instance)
	if len(r.dev.box) != 1 || tell.handoff.state != Awaiting {
		t.Fatal("refused delivery was lost")
	}
	if next := r.drainBox(r.dev, at.Add(time.Second)); next == nil {
		t.Fatal("retry missing")
	} else {
		r.DeliveryReceived(next.view())
	}
	requireWaits(t, r.Instance, "lead → dev")
	if r.drainBox(r.dev, at.Add(time.Second)) != nil {
		t.Fatal("duplicate delivery")
	}
}

func TestQuestionDisplayAcceptsOutsideOnlyOpener(t *testing.T) {
	r := newRing()
	outside := Party{outside: OutsideAgent, outsideMember: staffing.MemberRef{Launch: "audit", Name: "writer"}}
	tell := r.recordTell(outside, r.dev.Party(), "task", at, false)
	turn := r.start(r.dev, at.Add(time.Second))
	requireResult[restedOutcome](t, r.stop(r.dev, 3, at.Add(2*time.Second), "result"))

	// If an outside party is the sole waiter, the question uses its handoff.
	waiting := []Party{outside}
	q := &question{turn: turn, handoffs: []*handoff{tell.handoff}}
	r.logTurnResult(turnResult{Turn: turn, Outcome: newAskedOutcome(q, waiting)}, at.Add(2*time.Second))
	requireDisplay(t, r.Instance, "dev", "writer", "")
}
