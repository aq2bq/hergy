package app

import (
	"net/http"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"

	"github.com/aq2bq/hergy/internal/i18n"
)

// CheckDefinitionRename reads the entire connected session, before the screen's
// project filter. It is called under the same file locks that protect up.
func (a *Reader) CheckDefinitionRename(target domainplace.Project) error {
	read := a.readActivity()
	if read.Err != nil {
		return hqRefuse(http.StatusServiceUnavailable, i18n.T("web.rename.unavailable"))
	}
	if running, exists := staffingrex.RunFromDefinition(read.Runs, target); exists {
		return hqRefuse(http.StatusConflict, i18n.Tf("web.rename.running", running.Team.String()))
	}
	return nil
}
