package resource

import (
	"errors"
	"fmt"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/document"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/settings/definitionyaml"
	"github.com/aq2bq/hergy/internal/settings/resourcewrite"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/words"
)

type resourceRewrite struct{ path, before, after string }

func (s Scope) referenceDefinitions(old Observed) ([]catalog.ResourceReference, []string) {
	projects := []*catalog.Catalog{s.Catalog}
	if old.at.IsGlobal() && s.Projects != nil {
		all, err := s.Projects()
		if err != nil {
			return nil, []string{err.Error()}
		}
		projects = all
	}
	return s.Catalog.ResourceReferences(projects, old.at.Layer(), old.kind, old.name)
}

// ResourceUsers counts actual readers throughout the registered project scope.
func (s Scope) ResourceUsers(target Target) (int, *Failure) {
	kind, at, n := target.Values()
	refs, _ := s.referenceDefinitions(Observed{kind: kind, at: at, name: n})
	count := 0
	for _, ref := range refs {
		count += len(ref.Ops)
	}
	return count, nil
}
func (s Scope) prepareResourceReferences(old Observed, next domainplace.Ref) ([]resourceRewrite, *Failure) {
	refs, failures := s.referenceDefinitions(old)
	var writes []resourceRewrite
	for _, ref := range refs {
		text, err := ref.Catalog.Reader().Read(document.Doc{Path: ref.Path})
		if err != nil {
			failures = append(failures, ref.Path+": "+err.Error())
			continue
		}
		edited := text
		for _, op := range ref.Ops {
			// The parser records who refers to the name; only the destination changes.
			op = resourceReferenceDestination(op, next.Name())
			data, err := definitionyaml.EditYAML([]byte(edited), ref.Catalog.Display(ref.Path), op)
			if err != nil {
				failures = append(failures, ref.Path+": "+err.Error())
				break
			}
			edited = string(data)
		}
		if edited != text {
			writes = append(writes, resourceRewrite{path: ref.Path, before: text, after: edited})
		}
	}
	if len(failures) > 0 {
		return nil, &Failure{Text: words.Errorf("resources.references-unreadable", i18n.English, strings.Join(failures, "\n")).Error()}
	}
	return writes, nil
}
func writeResourceReferences(refs []resourceRewrite) *Failure {
	for i, ref := range refs {
		if err := resourcewrite.WriteIfUnchanged(ref.path, source.Hash(ref.before), ref.after); err != nil {
			return referenceWriteFailure(err, refs, i, ref.path)
		}
	}
	return nil
}
func referenceWriteFailure(err error, refs []resourceRewrite, done int, target string) *Failure {
	completed := make([]string, 0, done)
	pending := make([]string, 0, len(refs)-done+1)
	for i, ref := range refs {
		if i < done {
			completed = append(completed, ref.path)
		} else {
			pending = append(pending, ref.path)
		}
	}
	if done == len(refs) {
		pending = append(pending, target)
	}
	return &Failure{Text: words.Errorf("resources.references-write", i18n.English, strings.Join(completed, "\n"), strings.Join(pending, "\n"), fmt.Sprint(err)).Error(), Path: target, Internal: true, Conflict: errors.Is(err, resourcewrite.ErrChanged)}
}

func resourceReferenceDestination(op settings.DefinitionEdit, n string) settings.DefinitionEdit {
	if op.Kind == settings.OpSetMemberRole {
		op.Role = n
	} else {
		op.Profile = n
	}
	return op
}
