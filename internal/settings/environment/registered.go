package environment

import (
	"path/filepath"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/source"
)

// CatalogForRegistration preserves the caller's reader but selects the registered
// project's sources and the saved definition's layer directory.
func CatalogForRegistration(cat *catalog.Catalog, project domainplace.Project, definition string, layer domainplace.Selection, path domainplace.Project) *catalog.Catalog {
	if project.Compare(cat.Base()) == domainplace.Same && cat.TeamPath(definition, layer.String()).Compare(path) == domainplace.Same {
		return cat
	}
	env := Env{ProjectRoot: project, GlobalDir: cat.LayerDir(source.LayerGlobal), LocalDir: cat.LayerDir(source.LayerLocal)}
	if project.Compare(cat.Base()) != domainplace.Same {
		env.LocalDir = filepath.Join(project.String(), ".hergy")
	}
	candidate := env.Catalog(cat.Reader())
	if candidate.TeamPath(definition, layer.String()).Compare(path) == domainplace.Same {
		return candidate
	}
	// A different invocation may have a different XDG_CONFIG_HOME. The saved
	// YAML, rather than that invocation's global directory, owns this definition.
	dir := filepath.Dir(filepath.Dir(filepath.Dir(path.String())))
	if layer.Layer() == source.LayerGlobal {
		env.GlobalDir = dir
	} else {
		env.LocalDir = dir
	}
	return env.Catalog(cat.Reader())
}
