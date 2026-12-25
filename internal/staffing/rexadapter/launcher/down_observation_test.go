package launcher

import (
	"testing"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter"
)

func TestLegacyWorkerDownPrefersPaneLabelAndKeepsOtherPanes(t *testing.T) {
	worker, other := name.Observe("demo-helper"), name.Observe("demo-other")
	driver := downObservationTerminal{
		panes: []rexadapter.Pane{
			{ID: "named-worker", Label: worker, TabID: "worker-tab"},
			{ID: "named-other", Label: other, TabID: "worker-tab"},
			{ID: "unnamed", TabID: "worker-tab"},
			{ID: "stopped", Label: worker, TabID: "worker-tab"},
			{ID: "another-tab", Label: worker, TabID: "other-tab"},
		},
		agents: []rexadapter.Agent{
			{PaneID: "named-worker", Name: other},
			{PaneID: "named-other", Name: worker},
			{PaneID: "unnamed", Name: worker},
			{PaneID: "unnamed", Name: other},
		},
	}
	l := On(nil, name.Observe("demo"), place.Project{}, driver, 100)
	targets, otherPanes, err := l.workerDownPanes("worker-tab", worker, staffing.Down{})
	if err != nil || !otherPanes || len(targets) != 3 ||
		targets[0].pane != "named-worker" || targets[0].stopped ||
		targets[1].pane != "unnamed" || targets[1].stopped ||
		targets[2].pane != "stopped" || !targets[2].stopped {
		t.Fatalf("legacy worker down = %+v, shared tab %t, error %v", targets, otherPanes, err)
	}
}

type downObservationTerminal struct {
	Terminal
	panes  []rexadapter.Pane
	agents []rexadapter.Agent
}

func (d downObservationTerminal) DownInventory() (staffing.Down, []rexadapter.Pane, error) {
	return staffing.Down{}, d.panes, nil
}

func (d downObservationTerminal) LiveAgents() ([]rexadapter.Agent, error) {
	return d.agents, nil
}

func TestDownReportsCallerBeforeIssuingClose(t *testing.T) {
	const caller name.PaneID = "calling-pane"
	var notice staffing.DownNotice
	driver := downClosingTerminal{close: func(pane name.PaneID) error {
		if pane != caller || notice.Kind != staffing.DownClosingCaller || !notice.Pane.Caller || notice.Dry {
			t.Fatalf("caller close happened without its report: pane=%s, report=%+v", pane, notice)
		}
		return nil
	}}
	l := On(nil, name.Observe("demo"), place.Project{}, driver, 100).Observe(func(event Event) {
		notice, _ = event.Report.(staffing.DownNotice)
	})
	var result staffing.DownExecution
	if err := l.closePane(&result, downTarget{name: name.Observe("demo-lead"), pane: caller, self: true}, false); err != nil {
		t.Fatal(err)
	}
	if len(result.Panes) != 1 || result.Panes[0].Request != staffing.CloseRequestAccepted {
		t.Fatalf("caller close result = %+v", result.Panes)
	}
}

type downClosingTerminal struct {
	Terminal
	close func(name.PaneID) error
}

func (d downClosingTerminal) ClosePane(pane name.PaneID) error { return d.close(pane) }
