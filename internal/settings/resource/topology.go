package resource

import (
	"slices"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
)

// ApplyTopologyEdit limits the editable part of a running template to its graph.
func (s Scope) ApplyTopologyEdit(before File, ops []settings.TemplateEdit) (string, *Failure) {
	if len(ops) == 0 || slices.ContainsFunc(ops, func(op settings.TemplateEdit) bool {
		_, description := op.(settings.DescriptionEdit)
		return description
	}) {
		return "", &Failure{Text: i18n.T("web.prompt.check_names")}
	}
	return s.ApplyEdit(before.Path, before, Edit{Ops: ops})
}
