package catalog

import (
	"errors"

	"github.com/aq2bq/hergy/internal/domain/document"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/definitionyaml"
	"github.com/aq2bq/hergy/internal/source"
)

// ResourceReference is a physical definition and its edits for one role or
// profile rename. Each edit corresponds to one use of the resource.
type ResourceReference struct {
	Catalog *Catalog
	Path    string
	Ops     []settings.DefinitionEdit
}

// ResourceReferences visits every physical definition that can read a role
// or profile, including hidden definitions. A project override hides a
// global resource from that project's definitions.
func (c *Catalog) ResourceReferences(projects []*Catalog, resourceLayer string, kind domainplace.Kind, name string) ([]ResourceReference, []string) {
	seen := map[string]bool{}
	var out []ResourceReference
	var failures []string
	for _, cat := range projects {
		if resourceLayer == source.LayerGlobal {
			shadowed, err := cat.shadowsResource(kind, name)
			if err != nil {
				failures = append(failures, err.Error())
				continue
			}
			if shadowed {
				continue
			}
		}
		refs, bad := cat.resourceReferencesAt(source.LayerLocal, kind, name, seen)
		out = append(out, refs...)
		failures = append(failures, bad...)
	}
	if resourceLayer == source.LayerGlobal {
		refs, bad := c.resourceReferencesAt(source.LayerGlobal, kind, name, seen)
		out = append(out, refs...)
		failures = append(failures, bad...)
	}
	return out, failures
}

func (c *Catalog) shadowsResource(kind domainplace.Kind, name string) (bool, error) {
	if kind == domainplace.Role {
		_, held := c.LayerRole(source.LayerLocal, name)
		return held, nil
	}
	profiles, err := c.LayerProfiles(source.LayerLocal)
	_, held := profiles[name]
	return held, err
}

func (c *Catalog) resourceReferencesAt(layer string, kind domainplace.Kind, name string, seen map[string]bool) ([]ResourceReference, []string) {
	var out []ResourceReference
	var failures []string
	for _, row := range c.Definitions() {
		path := row.LocalPath
		if layer == source.LayerGlobal {
			path = row.GlobalPath
		}
		if path == "" || seen[path] {
			continue
		}
		seen[path] = true
		ops, err := c.referenceEdits(path, kind, name)
		if err != nil {
			failures = append(failures, path+": "+err.Error())
			continue
		}
		if len(ops) > 0 {
			out = append(out, ResourceReference{Catalog: c, Path: path, Ops: ops})
		}
	}
	return out, failures
}

func (c *Catalog) referenceEdits(path string, kind domainplace.Kind, name string) ([]settings.DefinitionEdit, error) {
	if _, ok, why := c.FileState(path); !ok {
		return nil, errors.New(why)
	}
	text, err := c.Reader().Read(document.Doc{Path: path})
	if err != nil {
		return nil, err
	}
	return definitionyaml.ReferenceEdits(text, kind, name)
}
