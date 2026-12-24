package app

import "context"

// RunningDefinitions reads the live team names grouped by their definition.
// An unavailable session preserves ls's definition-only fallback.
func RunningDefinitions() map[string][]string {
	out := map[string][]string{}
	if runs, err := discoverTeams(context.Background(), ""); err == nil {
		for _, t := range runs {
			out[t.Definition] = append(out[t.Definition], t.Team.String())
		}
	}
	return out
}
