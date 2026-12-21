package ops

import (
	"net/http"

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
	for _, running := range read.Runs {
		if running.State.Launch().TeamYAML.Compare(target) == domainplace.Same {
			return hqRefuse(http.StatusConflict, i18n.Tf("web.rename.running", running.Team.String()))
		}
	}
	return nil
}
