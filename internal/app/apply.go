package app

import (
	"github.com/aq2bq/hergy/internal/display"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/staffing"
)

// This file is what hergy hands a member when it sends the bootstrap prompt
// again: the prompt the current definition builds, headed with what changed since
// the prompt the member last read (d-36ef). The preamble is what tells the agent
// that the definition moved and that the text replaces the earlier bootstrap
// prompt without restarting its work.

// promptsToResend is the prompts a resend hands to the members: each member's
// current prompt, with the preamble when the running state shows a change. A
// member the record does not know, or one whose prompt is the prompt it already
// read, is sent as it is.
func promptsToResend(cat *catalog.Catalog, project domainplace.Project, r *Resolved, members []staffing.MemberStart) []staffing.MemberStart {
	out := append([]staffing.MemberStart(nil), members...)
	store, err := staffingfile.Open()
	if err != nil {
		return out
	}
	state, exists, err := store.Read(r.ModelTeamName())
	if err != nil || !exists || state.Launch().Project.Compare(project) != domainplace.Same {
		return out
	}
	launch := state.Staffing()
	for i := range out {
		changes := launch.CompareReceivedPrompt(out[i], deliveryDocs(cat, out[i].Documents), readLegacyPromptRule)
		out[i].Prompt = string(display.Preamble(display.RenderDeliveryChanges(changes, true))) + out[i].Prompt
	}
	return out
}
