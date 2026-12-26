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
	teamInstance, start := questionMember()
	driver := &questionTerminal{states: []string{"blocked", "idle", "idle"}}
	l := testLauncher([]staffing.MemberStart{start}, teamInstance.Observation(), driver, PromptRecording{Command: "up"})
	l.place(start.Name.String(), "fixture-pane")
	var waits []time.Duration
	l.WithWaitClock(nil, func(wait time.Duration) {
		if driver.prompt != "" {
			t.Error("bootstrap was submitted while waiting for readiness")
		}
		waits = append(waits, wait)
	})

	if err := l.start(&start, staffing.StartupUp{Instance: teamInstance.String(), Command: "hergy up demo"}, teamInstance.String()); err != nil {
		t.Fatal(err)
	}
	if driver.prompt != i18n.AgentText(start.Prompt) || !l.Received(start.Name.String()) {
		t.Fatalf("prompt = %q, received = %t", driver.prompt, l.Received(start.Name.String()))
	}
	if !slices.Equal(waits, []time.Duration{200 * time.Millisecond, time.Second}) {
		t.Fatalf("waits = %v", waits)
	}
}

func TestStartupWaitNamesTheTabWhereTheAnswerGoes(t *testing.T) {
	for _, tc := range []struct {
		name, agentTab, launcherTab, givenLabel, wantID, wantLabel string
		wantTabReads                                               int
	}{
		{
			name: "Rex tab takes precedence and supplies its label", agentTab: "rex-tab", launcherTab: "launcher-tab",
			wantID: "rex-tab", wantLabel: "Rex label", wantTabReads: 1,
		},
		{
			name: "launcher tab and supplied label", launcherTab: "launcher-tab", givenLabel: "Launcher label",
			wantID: "launcher-tab", wantLabel: "Launcher label",
		},
		{name: "no tab ID"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			teamInstance, start := questionMember()
			driver := &questionTerminal{
				states: []string{"idle", "idle"},
				tabID:  tc.agentTab,
				tabs: []rexadapter.Tab{
					{ID: "launcher-tab", Label: name.Observe("Other label")},
					{ID: "rex-tab", Label: name.Observe("Rex label")},
				},
			}
			l := testLauncher([]staffing.MemberStart{start}, teamInstance.Observation(), driver, PromptRecording{Command: "up"})
			l.progress.TabID = tc.launcherTab
			l.WithWaitClock(nil, func(time.Duration) {})

			var waits []staffing.StartupWait
			l.Observe(func(event Event) {
				if wait, ok := event.Report.(staffing.StartupWait); ok {
					waits = append(waits, wait)
				}
			})
			if err := l.awaitStartup(&start, staffing.StartupRefresh{}, tc.givenLabel); err != nil {
				t.Fatal(err)
			}
			if len(waits) != 1 || waits[0].TabID != tc.wantID || waits[0].Tab != tc.wantLabel {
				t.Errorf("startup waits = %+v, want one wait in tab %q named %q", waits, tc.wantID, tc.wantLabel)
			}
			if driver.tabReads != tc.wantTabReads {
				t.Errorf("tab reads = %d, want %d", driver.tabReads, tc.wantTabReads)
			}
		})
	}
}

func TestStartupImmediatelyRereadsAfterLosingReadiness(t *testing.T) {
	teamInstance, start := questionMember()
	driver := &questionTerminal{states: []string{"idle", "blocked", "idle", "idle"}}
	l := testLauncher([]staffing.MemberStart{start}, teamInstance.Observation(), driver, PromptRecording{Command: "up"})
	now := time.Unix(10, 0)
	var waits []time.Duration
	l.WithWaitClock(func() time.Time { return now }, func(wait time.Duration) {
		waits = append(waits, wait)
		now = now.Add(wait)
	})

	if err := l.awaitStartup(&start, staffing.StartupUp{Instance: teamInstance.String(), Command: "hergy up demo"}, "demo"); err != nil {
		t.Fatal(err)
	}
	if want := []time.Duration{time.Second, time.Second}; !slices.Equal(waits, want) {
		t.Errorf("waits = %v, want %v", waits, want)
	}
}

func questionMember() (name.InstanceName, staffing.MemberStart) {
	teamInstance, _ := name.ParseInstanceName("demo")
	short, _ := name.ParseMemberName("lead")
	member, _ := teamInstance.Member(short)
	return teamInstance, staffing.MemberStart{Name: member, Short: short.Short(), Prompt: "Read the plan."}
}

type questionTerminal struct {
	Terminal
	states   []string
	prompt   i18n.AgentText
	tabID    string
	tabs     []rexadapter.Tab
	tabReads int
}

func (*questionTerminal) Begin(name.PaneID, int) error {
	return &rexadapter.Failure{Kind: rexadapter.StartupQuestion, Cause: errors.New("startup question")}
}

func (r *questionTerminal) Lookup(name.Target) (rexadapter.Agent, error) {
	if len(r.states) == 0 {
		return rexadapter.Agent{}, errors.New("unexpected readiness check")
	}
	agent := rexadapter.Agent{Status: r.states[0], TabID: r.tabID}
	r.states = r.states[1:]
	return agent, nil
}

func (r *questionTerminal) Tabs() ([]rexadapter.Tab, error) {
	r.tabReads++
	return r.tabs, nil
}

func (r *questionTerminal) SubmitMemberPrompt(_ name.Target, input staffing.PromptInput, preamble i18n.AgentText, _ func() time.Time) (rexadapter.PromptSubmission, error) {
	r.prompt = preamble + i18n.AgentText(input.Body)
	return rexadapter.PromptSubmission{Result: staffing.ReceiptConfirmed}, nil
}

func testLauncher(starts []staffing.MemberStart, teamInstance name.Seen, driver Terminal, recording PromptRecording) *Launcher {
	return On(starts, teamInstance, place.Project{}, driver, 100, recording)
}
