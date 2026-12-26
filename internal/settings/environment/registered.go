package environment

import (
	"path/filepath"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/source"
)

// CatalogForRegistration uses the registered project and the saved template's
// layer directory with the caller's catalog dependencies.
func CatalogForRegistration(cat *catalog.Catalog, project domainplace.Project, template string, layer domainplace.Selection, path domainplace.Project) *catalog.Catalog {
	sameProject := project.Compare(cat.Base()) == domainplace.Same
	if sameProject && cat.TeamPath(template, layer.String()).Compare(path) == domainplace.Same {
		return cat
	}
	global, local := cat.LayerDir(source.LayerGlobal), cat.LayerDir(source.LayerLocal)
	if !sameProject {
		local = filepath.Join(project.String(), ".hergy")
	}
	candidate := cat.ForProject(project, global, local)
	if candidate.TeamPath(template, layer.String()).Compare(path) != domainplace.Same {
		// The saved YAML's layer directory may differ from this invocation's.
		dir := filepath.Dir(filepath.Dir(filepath.Dir(path.String())))
		if layer.Layer() == source.LayerGlobal {
			global = dir
		} else {
			local = dir
		}
		candidate = cat.ForProject(project, global, local)
	}
	if !sameProject {
		_, inRepo := gitRoot(project.String())
		candidate = candidate.InRepo(inRepo)
	}
	return candidate
}
