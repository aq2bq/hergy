package settings

import domainname "github.com/aq2bq/hergy/internal/domain/name"

// PromptExecutable chooses the executable spelling used in a built prompt.
func PromptExecutable(path string, readingError error) string {
	if readingError != nil || path == "" {
		return "hergy"
	}
	return path
}

// PromptRunName uses the definition name when no run name was supplied.
func PromptRunName(definition domainname.DefinitionName, runName string) string {
	if runName == "" {
		return definition.String()
	}
	return runName
}
