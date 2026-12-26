package resource

import (
	"errors"
	"os"
	"path/filepath"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/scaffold"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/settings/newtemplate"
)

// StarterTemplate is the shared resource model.
type StarterTemplate struct {
	Written               newtemplate.Written
	HasRoles, HasProfiles bool
}

// CreateStarterTemplate owns the CLI's starter selection and file writes.
func CreateStarterTemplate(cat *catalog.Catalog, name domainname.TemplateName, layer, lang string) (StarterTemplate, error) {
	var out StarterTemplate
	dir := filepath.Join(cat.LayerDir(layer), "teams", name.String())
	if _, err := os.Stat(dir); err == nil {
		return out, i18n.Errorf("error.new_exists", name.String(), cat.Display(dir))
	} else if !errors.Is(err, os.ErrNotExist) {
		return out, err
	}
	files, err := scaffold.Template(lang)
	if err != nil {
		return out, err
	}
	out.HasRoles = newtemplate.HasRoles(cat)
	out.HasProfiles, err = newtemplate.HasProfiles(cat)
	if err != nil {
		return out, err
	}
	out.Written, err = newtemplate.Write(newtemplate.In{Catalog: cat, Layer: layer, Name: name.String(), Lang: lang, Files: files, Starter: true, StarterRoles: !out.HasRoles, StarterProfile: !out.HasProfiles})
	return out, err
}
