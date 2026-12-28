package app

import (
	"slices"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/prompt"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/words"
)

func hasHumanEdge(member *staffing.MemberStart) bool {
	return slices.Contains(member.Turns, (settings.Human{}).ID().String())
}

func withParentPrompt(member staffing.MemberStart, parent name.InstanceName, lang string) staffing.MemberStart {
	address := staffing.TeamAddress{Instance: parent}
	member.Prompt, member.Segments = prompt.ForParent(lang, address.String(), hasHumanEdge(&member), member.Segments)
	return member
}

func teamPrompt(r *Resolved, lang string, warnings *recordingWarnings) func(*staffing.MemberStart) i18n.AgentText {
	return func(member *staffing.MemberStart) i18n.AgentText {
		store, err := staffingfile.Open()
		if err != nil {
			warnings.relationsFailed(err)
			return i18n.AgentText(member.Prompt)
		}
		relations, err := store.Relations()
		if err != nil {
			warnings.relationsFailed(err)
			return i18n.AgentText(member.Prompt)
		}
		run := staffing.Run{Instance: r.Instance.Name.String(), Launch: r.generation}
		body := member.Prompt
		if parent, ok := relations.ParentOf(run); ok {
			instance, _ := name.ParseInstanceName(parent.Instance)
			body = withParentPrompt(*member, instance, lang).Prompt
		}
		if !hasHumanEdge(member) {
			return i18n.AgentText(body)
		}
		return pairPrompt(relations.Of(run), lang) + i18n.AgentText(body)
	}
}

func pairPrompt(others []staffing.Counterpart, lang string) i18n.AgentText {
	for _, other := range others {
		if other.Kind == "pair" {
			instance, _ := name.ParseInstanceName(other.Run.Instance)
			address := staffing.TeamAddress{Instance: instance}
			return i18n.Textf(lang, "relations.prompt_tell", words.TermID("pair").Text(lang), address) + "\n\n"
		}
	}
	return ""
}
