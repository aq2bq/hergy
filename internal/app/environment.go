package app

import "context"

// RunningTemplates reads the live team instance names grouped by their template.
// An unavailable session preserves ls's template-only fallback.
func RunningTemplates() map[string][]string {
	out := map[string][]string{}
	if runs, err := discoverInstances(context.Background(), ""); err == nil {
		for _, t := range runs {
			out[t.Template] = append(out[t.Template], t.Instance.String())
		}
	}
	return out
}
