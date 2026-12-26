package app

import "context"

// RunningTemplates reads the live team names grouped by their definition.
// An unavailable session preserves ls's definition-only fallback.
func RunningTemplates() map[string][]string {
	out := map[string][]string{}
	if runs, err := discoverInstances(context.Background(), ""); err == nil {
		for _, t := range runs {
			out[t.Template] = append(out[t.Template], t.Instance.String())
		}
	}
	return out
}
