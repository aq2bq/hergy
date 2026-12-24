package rexadapter

import (
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
)

// TellWorkers returns hired workers with both a witnessed agent and a
// witnessed worker tab recorded for the launch.
func TellWorkers(launch *staffing.Launch, agents []Agent, tabs []name.Seen) []name.Seen {
	if launch == nil {
		return nil
	}
	live := make(map[string]bool, len(agents))
	for _, agent := range agents {
		live[agent.Name.String()] = true
	}
	workers := make(map[string]bool, len(tabs))
	for _, tab := range tabs {
		if name.IsWorkerTab(tab, launch.Name().Observation()) {
			workers[tab.String()] = true
		}
	}
	seen := map[string]bool{}
	var result []name.Seen
	for _, hire := range launch.Hires() {
		if live[hire.Name] && workers[hire.Tab] && !seen[hire.Name] {
			result = append(result, name.Observe(hire.Name))
			seen[hire.Name] = true
		}
	}
	return result
}
