package launcher

import (
	"io"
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
	l := On(nil, name.Observe("demo"), place.Project{}, driver, 100, io.Discard)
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
