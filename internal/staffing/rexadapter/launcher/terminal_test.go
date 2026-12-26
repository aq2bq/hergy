package launcher

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter"
)

func TestQuestionWaitsForReadyBeforeBootstrap(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	teamInstance, _ := name.ParseInstanceName("demo")
	node, _ := name.ParseMemberName("lead")
	member, _ := teamInstance.Member(node)
	start := staffing.MemberStart{Name: member, Short: node.Short(), Prompt: "Read the plan."}
	driver := &questionTerminal{states: []string{"blocked", "idle", "idle"}}
	l := On([]staffing.MemberStart{start}, teamInstance.Observation(), place.Project{}, driver, 100)
	l.place(member.String(), "fixture-pane")
	var waits []time.Duration
	l.WithWaitClock(nil, func(wait time.Duration) {
		if driver.prompt != "" {
			t.Error("bootstrap was submitted while waiting for readiness")
		}
		waits = append(waits, wait)
	})

	if err := l.start(&start, staffing.StartupContinuation{Operation: staffing.StartupUp, Instance: teamInstance.String(), Up: "hergy up demo"}, teamInstance.String()); err != nil {
		t.Fatal(err)
	}
	if driver.prompt != i18n.AgentText(start.Prompt) || !l.Received(member.String()) {
		t.Fatalf("prompt = %q, received = %t", driver.prompt, l.Received(member.String()))
	}
	if !slices.Equal(waits, []time.Duration{200 * time.Millisecond, time.Second}) {
		t.Fatalf("waits = %v", waits)
	}
}

type questionTerminal struct {
	Terminal
	states []string
	prompt i18n.AgentText
}

func (*questionTerminal) Begin(name.PaneID, int) error {
	return &rexadapter.Failure{Kind: rexadapter.StartupQuestion, Cause: errors.New("startup question")}
}

func (r *questionTerminal) Lookup(name.Target) (rexadapter.Agent, error) {
	if len(r.states) == 0 {
		return rexadapter.Agent{}, errors.New("unexpected readiness check")
	}
	agent := rexadapter.Agent{Status: r.states[0]}
	r.states = r.states[1:]
	return agent, nil
}

func (r *questionTerminal) SubmitMemberPrompt(_ name.Target, input staffing.PromptInput, preamble i18n.AgentText, _ func() time.Time) (rexadapter.PromptSubmission, error) {
	r.prompt = preamble + i18n.AgentText(input.Body)
	return rexadapter.PromptSubmission{Result: staffing.ReceiptConfirmed}, nil
}
