package app

import (
	"github.com/aq2bq/hergy/internal/display"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/staffing"
)

// resendPreambles describes template changes for the members receiving a new
// prompt. The original prompt remains available for the receipt.
func resendPreambles(cat *catalog.Catalog, project domainplace.Project, r *Resolved, members []staffing.MemberStart) map[string]i18n.AgentText {
	store, err := staffingfile.Open()
	if err != nil {
		return nil
	}
	state, exists, err := store.Read(r.ModelInstanceName())
	if err != nil || !exists || state.Launch().Project.Compare(project) != domainplace.Same {
		return nil
	}
	launch := state.Staffing()
	out := make(map[string]i18n.AgentText, len(members))
	for _, member := range members {
		out[member.Name.String()] = resendPreamble(launch, cat, member)
	}
	return out
}

func resendPreamble(launch *staffing.Launch, cat *catalog.Catalog, member staffing.MemberStart) i18n.AgentText {
	changes := launch.CompareLastPrompt(member, deliveryDocs(cat, member.Documents), readLegacyPromptRule)
	return display.Preamble(display.RenderDeliveryChanges(changes, true))
}
