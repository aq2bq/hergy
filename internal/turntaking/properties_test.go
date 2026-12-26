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

const (
	eventSeeds    = 64
	eventsPerSeed = 300
)

func TestTurnTakingInvariantsAcrossEventSequences(t *testing.T) {
	for seed := int64(1); seed <= eventSeeds; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			checkEventSequence(t, seed)
		})
	}
}

func checkEventSequence(t *testing.T, seed int64) {
	random := rand.New(rand.NewSource(seed))
	r := newRing()
	now := at
	recovery := map[*Member]bool{}
	var attempts []*boxDelivery
	var seenTurns []*turn
	var agents []*Agent
	var tells []*tell
	hireTargets := map[*handoff]staffing.HireRef{}
	var hireRef int
	rehired := 0
	var history []string
	fail := func(format string, args ...any) {
		t.Helper()
		t.Fatalf("seed=%d: %s\n%s", seed, fmt.Sprintf(format, args...), strings.Join(history, "\n"))
	}
	log := func(step int, description string) {
		history = append(history, fmt.Sprintf("%03d %v %s", step, now.Sub(at), description))
	}
	for step := range eventsPerSeed {
		m := r.members[random.Intn(len(r.members))]
		a := m.Agent()
		if !slices.Contains(agents, a) {
			agents = append(agents, a)
		}
		switch random.Intn(15) {
		case 0, 1: // Direct tell, outside tell, self-tell, and tell human.
			from := r.members[random.Intn(len(r.members))].Party()
			to := m.Party()
			switch random.Intn(5) {
			case 0:
				from = FromOutside(OutsideUnidentified)
			case 1:
				to = FromOutside(Human)
			}
			log(step, fmt.Sprintf("tell %s → %s (recovery=%v)", from.Label(), to.Label(), recovery[m]))
			before := len(r.handoffs)
			tell := r.recordTell(from, to, "text", now, recovery[m])
			if from.member == to.member {
				if tell != nil || len(r.handoffs) != before {
					fail("accepted self-tell or outside-to-outside tell")
				}
			} else {
				if tell == nil || len(r.handoffs) != before+1 || r.handoffs[before] != tell.handoff {
					fail("accepted tell did not create exactly one handoff")
				}
				tells = append(tells, tell)
			}
		case 2:
			first := random.Intn(3) == 0
			log(step, fmt.Sprintf("working %s first=%v", m.Name, first))
			r.workingStarted(a, now, first)
		case 3:
			log(step, "baseline stopped "+m.Name)
			a.ReadStatus(Done, now)
		case 4:
			reported := random.Intn(2) == 0
			log(step, fmt.Sprintf("stop %s seq=%d reports done=%v", m.Name, step+1, reported))
			a.ReadStatus(Done, now)
			if reported {
				r.observeStop(a, ObservedStop{Kind: ReportedDone, Seq: step + 1, SeenAt: now, ReportedAt: now})
			}
		case 5:
			caller := a
			if random.Intn(4) == 0 {
				caller = agents[random.Intn(len(agents))]
			}
			log(step, fmt.Sprintf("turn-done %s current-agent=%v", caller.member.Name, caller == caller.member.Agent()))
			result, dropped := r.turnDone(caller, now, "claude", "nobody", nil, true)
			if caller != caller.member.Agent() && (result != nil || !dropped) {
				fail("stale agent's completion was accepted")
			}
			if result != nil {
				if delivered, ok := result.Outcome.(answerDeliveredOutcome); ok {
					attempts = append(attempts, delivered.Delivery)
				}
			}
		case 6:
			log(step, "replace agent "+m.Name)
			r.AgentReplaced(m)
		case 7:
			recovery[m] = !recovery[m]
			log(step, fmt.Sprintf("recovery %s=%v", m.Name, recovery[m]))
			if recovery[m] {
				a.ReadStatus(Unknown, now)
			} else {
				a.ReadStatus(Idle, now)
			}
		case 8:
			log(step, "drain box for "+m.Name)
			if !recovery[m] {
				if delivery := r.drainBox(m, now); delivery != nil {
					attempts = append(attempts, delivery)
				}
			}
		case 9:
			if len(attempts) == 0 {
				log(step, "no delivery to fail")
				break
			}
			index := random.Intn(len(attempts))
			log(step, fmt.Sprintf("delivery %d final failure", index))
			r.deliveryFailed(attempts[index], now)
		case 10:
			if q := m.question; q != nil {
				log(step, "fail question for "+m.Name)
				r.questionFailed(q, now)
			} else if len(attempts) != 0 {
				index, retry := random.Intn(len(attempts)), random.Intn(2) == 0
				log(step, fmt.Sprintf("delivery %d retry=%v", index, retry))
				if retry {
					r.RequeueDelivery(attempts[index].view())
				} else {
					r.DeliveryReceived(attempts[index].view())
				}
			} else {
				log(step, "no question or delivery to finish")
			}
		case 11:
			if len(r.members) <= 1 || random.Intn(2) == 0 {
				name := fmt.Sprintf("member-%d", step)
				log(step, "add "+name)
				r.AddMember(name)
			} else {
				log(step, "remove "+m.Name)
				keep := slices.DeleteFunc(slices.Clone(r.members), func(member *Member) bool { return member == m })
				r.Roster(now, keep...)
			}
		case 12:
			now = now.Add(time.Duration(random.Intn(30)+1) * time.Second)
			log(step, "advance time")
		case 13:
			log(step, "waiting for permission "+m.Name)
			a.ReadStatus(WaitingForPermission, now)
		case 14:
			var oldWorker *Member
			for _, member := range r.members {
				if member.Ref().Hire != (staffing.HireRef{}) {
					oldWorker = member
					break
				}
			}
			if oldWorker == nil {
				hireRef++
				log(step, fmt.Sprintf("hire scroll ref=%d by %s", hireRef, m.Name))
				if r.Hire(m, "scroll", hireRef) == nil {
					fail("first hire was rejected")
				}
				break
			}
			if len(r.members) < 2 {
				log(step, "cannot rehire without a hirer")
				break
			}
			hirer := r.members[0]
			if hirer == oldWorker {
				hirer = r.members[1]
			}
			oldAgent := oldWorker.Agent()
			oldRef := oldWorker.Ref().Hire
			keep := slices.DeleteFunc(slices.Clone(r.members), func(member *Member) bool { return member == oldWorker })
			r.Roster(now, keep...)
			hireRef++
			log(step, fmt.Sprintf("down/hire %s refs=%v→%d", oldWorker.Name, oldRef, hireRef))
			worker := r.Hire(hirer, oldWorker.Name, hireRef)
			if worker == nil || worker == oldWorker || worker.hire.Hire != hireReference(worker.Name, hireRef) {
				fail("rehire reused worker identity")
			}
			result, dropped := r.turnDone(oldAgent, now, "claude", "old worker", nil, false)
			if result != nil || !dropped {
				fail("old hire's turn-done reached the rehired worker")
			}

			rehired++

		}
		for _, member := range r.members {
			current := member.Agent()
			if turn := current.current; turn != nil && !slices.Contains(seenTurns, turn) {
				seenTurns = append(seenTurns, turn)
			}
			if current.stop != nil {
				r.checkStop(current, *current.stop, now, "stop result")
			}
			r.settleHandoffs(current, now)
		}

		open := map[*Agent]int{}
		for _, turn := range seenTurns {
			if isOpenTurn(turn) {
				open[turn.agent]++
				if open[turn.agent] > 1 || turn.agent.member.Agent() != turn.agent {
					fail("agent %s has multiple or stale open turns", turn.agent.member.Name)
				}
			}
		}
		for _, tell := range tells {
			found := 0
			for _, h := range r.handoffs {
				if h == tell.handoff {
					found++
				}
			}
			if found != 1 || (tell.message != nil && tell.message.handoff != tell.handoff) {
				fail("accepted tell lost or duplicated its handoff")
			}
		}
		for _, h := range r.handoffs {
			from, to := h.From().member, h.To().member
			if to != nil && to.Ref().Hire != (staffing.HireRef{}) {
				if prior, recorded := hireTargets[h]; recorded && prior != to.Ref().Hire {
					fail("worker handoff rebound from hire %v to %v", prior, to.Ref().Hire)
				}
				hireTargets[h] = to.Ref().Hire
				if h.edge != nil && h.edge.Hire != to.Ref().Hire {
					fail("hire edge and handoff disagree")
				}
				if h.turn != nil && h.turn.agent.member != to {
					fail("old handoff attached to a different worker turn")
				}
			}
			if from == to {
				fail("handoff has identical parties")
			}
			if h.state != Removed && ((from != nil && !slices.Contains(r.members, from)) ||
				(to != nil && !slices.Contains(r.members, to))) {
				fail("handoff references a departed member")
			}
			if h.state != Awaiting {
				continue
			}
			if h.message.state == Undelivered || h.message.state == MessageRemoved {
				fail("final message retained Awaiting")
			}
			if to.Agent().readiness.acceptsBox() && len(to.box) == 0 && to.question == nil &&
				now.Sub(to.Agent().stoppedAt) >= OpenGrace && now.Sub(h.message.at) >= OpenGrace &&
				now.Sub(h.message.lastAttempt) >= OpenGrace {
				fail("eligible awaiting handoff did not end")
			}
		}
	}

	if rehired == 0 {
		fail("seed did not exercise same-name rehire")
	}
	now = now.Add(time.Hour)
	log(eventsPerSeed, "final grace sweep")
	for _, member := range r.members {
		r.settleHandoffs(member.Agent(), now)
		if member.Agent().readiness.acceptsBox() && len(member.box) == 0 && member.question == nil {
			for _, h := range r.handoffs {
				if h.To() == member.Party() && h.state == Awaiting {
					fail("awaiting remained after an hour at %s", member.Name)
				}
			}
		}
	}
}
