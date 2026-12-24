package rexadapter

import (
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
)

// TellWorkers returns registered hires whose current agent is observed.
func TellWorkers(launch *staffing.Launch, agents []Agent) []name.Seen {
	if launch == nil {
		return nil
	}
	var workers []name.Seen
	for _, hire := range launch.Hires() {
		current, ok := launch.Agent(hire.Name)
		if !ok {
			continue
		}
		for _, agent := range agents {
			if agent.Name.String() == hire.Name && staffing.PaneRef(agent.PaneID) == current.Ref.Pane {
				workers = append(workers, agent.Name)
				break
			}
		}
	}
	return workers
}
