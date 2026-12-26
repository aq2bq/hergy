package app

import (
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/words"
)

func teamPromptPreamble(r *Resolved, warnings *recordingWarnings) func(*staffing.MemberStart) i18n.AgentText {
	return func(member *staffing.MemberStart) i18n.AgentText {
		if !slices.Contains(member.Turns, (settings.Human{}).ID().String()) {
			return ""
		}
		store, err := staffingfile.Open()
		if err != nil {
			warnings.relationsFailed(err)
			return ""
		}
		relations, err := store.Relations()
		if err != nil {
			warnings.relationsFailed(err)
			return ""
		}
		run := staffing.Run{Instance: r.Instance.Name.String(), Launch: r.generation}
		return relationPrompt(relations.Of(run))
	}
}

func relationPrompt(others []staffing.Counterpart) i18n.AgentText {
	var guide strings.Builder
	for _, other := range others {
		if other.Kind != "parent" && other.Kind != "pair" {
			continue
		}
		instance, _ := name.ParseInstanceName(other.Run.Instance)
		address := staffing.TeamAddress{Instance: instance}
		role := words.TermID(other.Kind).Text(i18n.HandedLanguage())
		guide.WriteString(string(i18n.Handedf("relations.prompt_tell", role, address)))
		guide.WriteString("\n")
	}
	if guide.Len() > 0 {
		guide.WriteString("\n")
	}
	return i18n.AgentText(guide.String())
}
