package app

import (
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings/environment"
)

// unlistedProjectNote is the line a start prints when config.yaml lists projects
// and leaves this one out: hergy serve does not show the team instance, and one command
// lists the project (n-ab6c). It is empty when the project is listed, when the
// file lists none (serve then shows the project it is started in), and when the
// file does not read.
func unlistedProjectNote(env environment.Env) string {
	if !env.ProjectUnlisted() {
		return ""
	}
	return i18n.Tf("start.project_unlisted", env.DisplayPath(env.ConfigPath()), environment.ProjectArgument(env))
}
