package ops

import (
	"errors"
	"fmt"
	"strings"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/resourcewrite"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/settings/definitionyaml"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/words"
)

type resourceRewrite struct{ path, before, after string }

func (s ResourceScope) referenceDefinitions(old SeenResource) ([]catalog.ResourceReference, []string) {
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
func (s ResourceScope) ResourceUsers(target ResourceTarget) (int, *ResourceFailure) {
	kind, at, n := target.values()
	refs, _ := s.referenceDefinitions(SeenResource{kind: kind, at: at, name: n})
	count := 0
	for _, ref := range refs {
		count += len(ref.Ops)
	}
	return count, nil
}
func (s ResourceScope) prepareResourceReferences(old SeenResource, next domainplace.Ref) ([]resourceRewrite, *ResourceFailure) {
	refs, failures := s.referenceDefinitions(old)
	var writes []resourceRewrite
	for _, ref := range refs {
		text, err := ref.Catalog.Reader().Read(source.Doc{Path: ref.Path})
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
		return nil, &ResourceFailure{Text: words.Errorf("resources.references-unreadable", i18n.English, strings.Join(failures, "\n")).Error()}
	}
	return writes, nil
}
func writeResourceReferences(refs []resourceRewrite) *ResourceFailure {
	for i, ref := range refs {
		if err := resourcewrite.WriteIfUnchanged(ref.path, source.Hash(ref.before), ref.after); err != nil {
			return referenceWriteFailure(err, refs, i, ref.path)
		}
	}
	return nil
}
func referenceWriteFailure(err error, refs []resourceRewrite, done int, target string) *ResourceFailure {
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
	return &ResourceFailure{Text: words.Errorf("resources.references-write", i18n.English, strings.Join(completed, "\n"), strings.Join(pending, "\n"), fmt.Sprint(err)).Error(), Path: target, Internal: true, Conflict: errors.Is(err, resourcewrite.ErrChanged)}
}

func resourceReferenceDestination(op definitionyaml.Op, n string) definitionyaml.Op {
	if op.Kind == definitionyaml.OpSetMemberRole {
		op.Role = n
	} else {
		op.Profile = n
	}
	return op
}
