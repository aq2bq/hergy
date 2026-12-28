package prompt

import (
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings/prompttext"
)

// ForParent replaces the generated contact and turn instructions in the
// delivery copy. The original prompt remains the template drift baseline.
func ForParent(lang, address string, hasHumanEdge bool, segments []prompttext.Segment) (string, []prompttext.Segment) {
	var parent, choice i18n.AgentText
	if hasHumanEdge {
		parent = i18n.Textf(lang, "contact.parent", address)
		choice = i18n.Textf(lang, "contact.parent_choice", address)
	}
	segments = slices.Clone(segments)
	var text strings.Builder
	for i := range segments {
		part := &segments[i]
		switch part.Kind {
		case "contact":
			part.Text = string(i18n.Textf(lang, "contact.guide_child", parent, choice))
		case "turns":
			part.Text = strings.ReplaceAll(part.Text, string(i18n.Text(lang, "turns.human_item")), string(i18n.Textf(lang, "turns.parent_item", address)))
		}
		text.WriteString(part.Text)
	}
	return text.String(), segments
}
