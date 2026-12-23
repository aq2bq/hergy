package profile

import "slices"

// KindChoice is a kind offered by the profile editor. Profiles can also name
// kinds outside this list.
type KindChoice struct {
	Name  string `json:"name"`
	Quick bool   `json:"quick"`
}

var choices = []KindChoice{
	{Name: "claude", Quick: true},
	{Name: "codex", Quick: true},
	{Name: "opencode", Quick: true},
	{Name: "gemini", Quick: true},
	{Name: "pi"},
	{Name: "cursor"},
	{Name: "devin"},
	{Name: "agy"},
	{Name: "cline"},
	{Name: "omp"},
	{Name: "mastracode"},
	{Name: "copilot"},
	{Name: "kimi"},
	{Name: "kiro"},
	{Name: "droid"},
	{Name: "amp"},
	{Name: "grok"},
	{Name: "hermes"},
	{Name: "kilo"},
	{Name: "qodercli"},
	{Name: "qwen"},
	{Name: "letta"},
	{Name: "maki"},
	{Name: "muse"},
}

// KindChoices supplies the profile editor's buttons and select in display order.
func KindChoices() []KindChoice { return slices.Clone(choices) }

// KindOrder puts unlisted kinds after the offered choices.
func KindOrder(kind string) int {
	for i, choice := range choices {
		if choice.Name == kind {
			return i
		}
	}
	return len(choices)
}

// KindClass is the color class shared by a kind's button and its other labels.
func KindClass(kind string) string {
	for _, choice := range choices {
		if choice.Name == kind && choice.Quick {
			return "k-" + kind
		}
	}
	return ""
}
