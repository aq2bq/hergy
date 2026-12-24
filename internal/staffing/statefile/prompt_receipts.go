package statefile

import (
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
)

// ReceiptsByName indexes the current launch's latest confirmed receipts.
func (state Reading) ReceiptsByName() map[string]Receipt {
	out := map[string]Receipt{}
	for _, receipt := range state.Members() {
		out[receipt.Name] = receipt
	}
	return out
}

// MatchesDefinition reports whether the name, project, and exact file agree with the registration.
func (launch LaunchInputs) MatchesDefinition(definition string, project, path domainplace.Project) bool {
	return launch.Definition.String() == definition && launch.Project.Compare(project) == domainplace.Same &&
		launch.TeamYAML.Compare(path) == domainplace.Same
}

// ReceiptFor reads a member's confirmed prompt for the exact registered definition.
func (state Reading) ReceiptFor(project, target domainplace.Project, definition, member string) (Receipt, bool) {
	if !state.Launch().MatchesDefinition(definition, project, target) {
		return Receipt{}, false
	}
	for _, receipt := range state.Members() {
		if receipt.Short == member {
			return receipt, true
		}
	}
	return Receipt{}, false
}
