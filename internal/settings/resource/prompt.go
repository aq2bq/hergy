package resource

import (
	"path/filepath"

	"github.com/aq2bq/hergy/internal/domain/document"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/settings/definitionyaml"
	"github.com/aq2bq/hergy/internal/source"
)

// PromptOverlay edits a draft or a checked saved definition before building prompts.
func PromptOverlay(cat *catalog.Catalog, name string, at domainplace.Place, hash string, draft *DefinitionDraft, ops []settings.DefinitionEdit) (*catalog.Catalog, *Failure) {
	path := cat.TeamYAML(name, at.Layer())
	if draft != nil {
		cat = cat.With(path, draft.Team).With(filepath.Join(filepath.Dir(path), "agreement.md"), draft.Agreement)
	}
	text, err := cat.Reader().Read(document.Doc{Path: path})
	if err != nil {
		return nil, &Failure{Text: err.Error()}
	}
	if draft == nil && hash != source.Hash(text) {
		return nil, &Failure{Status: 409, Text: i18n.T("web.prompt.definition_changed")}
	}
	edited, err := definitionyaml.ApplyEdits(text, cat.Display(path), ops)
	if err != nil {
		return nil, &Failure{Text: err.Error()}
	}
	return cat.With(path, edited), nil
}
