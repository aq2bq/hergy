package resource

import (
	"slices"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
)

// ApplyTopologyEdit limits the editable part of a running definition to its graph.
func (s Scope) ApplyTopologyEdit(before File, ops []settings.DefinitionEdit) (string, *Failure) {
	if len(ops) == 0 || slices.ContainsFunc(ops, func(op settings.DefinitionEdit) bool { return op.Kind == settings.OpSetDescription }) {
		return "", &Failure{Text: i18n.T("web.prompt.check_names")}
	}
	return s.ApplyEdit(before.Path, before, Edit{Ops: ops})
}
