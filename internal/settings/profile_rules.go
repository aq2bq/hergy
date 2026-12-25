package settings

import "github.com/aq2bq/hergy/internal/domain/agentmodel"

// ProfileRules describes the CLI-specific validation and launch projection
// supplied when a catalog is built.
type ProfileRules interface {
	Problems(string, agentmodel.Settings, []string, map[string]string) []agentmodel.Problem
	Expand(string, agentmodel.Settings, []string, map[string]string) ([]string, map[string]string, error)
}
