package ops

import (
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

func memberReceipts(state staffingfile.Reading) map[string]staffingfile.Receipt {
	out := map[string]staffingfile.Receipt{}
	for _, receipt := range state.Members() {
		out[receipt.Name] = receipt
	}
	return out
}

// lastPromptReceipt reads only this run's exact definition and member.
func lastPromptReceipt(state staffingfile.Reading, project, target domainplace.Project, definition, member string) (staffingfile.Receipt, bool) {
	launch := state.Launch()
	if launch.Definition.String() != definition || launch.Project.Compare(project) != domainplace.Same || launch.TeamYAML.Compare(target) != domainplace.Same {
		return staffingfile.Receipt{}, false
	}
	for _, receipt := range state.Members() {
		if receipt.Short == member {
			return receipt, true
		}
	}
	return staffingfile.Receipt{}, false
}
