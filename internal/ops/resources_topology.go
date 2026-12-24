package ops

import (
	"errors"
	"slices"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/settings/definitionfile"
	"github.com/aq2bq/hergy/internal/settings/definitionyaml"
	"github.com/aq2bq/hergy/internal/settings/resource"
	"github.com/aq2bq/hergy/internal/source"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

// RunTopology is one reading of a running team's figure. A failed merge still
// has a version, so the person can explicitly return to the source definition.
type RunTopology struct {
	resource.File
	Definition *definitionfile.File
	Modified   bool
	Problem    string
	scope      resource.Scope
	state      staffingfile.Reading
	base       string
}

func topologyText(state staffingfile.Reading, base string) (string, error) {
	change := state.Topology()
	if change.Edited == "" {
		return base, nil
	}
	return definitionyaml.MergeTopology(change.Base, change.Edited, base)
}

func topologyCatalog(cat *catalog.Catalog, state staffingfile.Reading) (*catalog.Catalog, error) {
	if state.Topology().Edited == "" {
		return cat, nil
	}
	launch := state.Launch()
	path := cat.TeamYAML(launch.Definition.String(), launch.Layer.Layer())
	base, err := cat.Reader().Read(source.Doc{Path: path})
	if err != nil {
		return nil, err
	}
	text, err := topologyText(state, base)
	if err != nil {
		return nil, err
	}
	return cat.With(path, text), nil
}

// OpenTopology checks both live membership and the exact registered source.
// The running project matters even when the definition is global.
func OpenTopology(s resource.Scope, ref domainplace.Ref, team string, runs []PromptRun) (RunTopology, *resource.Failure) {
	var out RunTopology
	name, err := domainname.ParseTeamName(team)
	if err != nil {
		return out, &resource.Failure{Text: err.Error()}
	}
	missing := &resource.Failure{Missing: true, Text: i18n.T("web.prompt.no_running")}
	if ref.Kind() != domainplace.Definition || !slices.ContainsFunc(runs, func(run PromptRun) bool {
		return run.Team.String() == team && run.Project.Compare(s.Catalog.Base()) == domainplace.Same
	}) {
		return out, missing
	}
	store, err := staffingfile.Open()
	if err != nil {
		return out, &resource.Failure{Internal: true, Text: err.Error()}
	}
	state, exists, err := store.Read(name)
	if err != nil {
		return out, &resource.Failure{Internal: true, Text: err.Error()}
	}
	launch := state.Launch()
	layer := ref.Place().Layer()
	if !exists || launch.Definition.String() != ref.Name() || launch.Layer.Layer() != layer ||
		launch.Project.Compare(s.Catalog.Base()) != domainplace.Same ||
		launch.TeamYAML.Compare(s.Catalog.TeamPath(ref.Name(), layer)) != domainplace.Same {
		return out, missing
	}
	file, bad := s.ReadResource(resource.ModelTarget(ref), resource.Main)
	if bad != nil {
		return out, bad
	}
	if !file.Exists {
		return out, missing
	}
	out = RunTopology{File: file, scope: s, base: file.Text, state: state, Modified: state.Topology().Edited != ""}
	out.Hash = state.TopologyHash(file.Text)
	text, err := topologyText(state, file.Text)
	if err != nil {
		out.Problem = err.Error()
		return out, nil
	}
	out.Text = text
	out.scope.Catalog = s.Catalog.With(file.Path, text)
	out.Definition, err = out.scope.Catalog.Definition(ref.Name(), layer)
	if err != nil && out.Definition == nil {
		out.Problem = err.Error()
	}
	return out, nil
}

func topologyChanged() *resource.Failure {
	return &resource.Failure{Status: 409, Text: i18n.T("web.prompt.definition_changed")}
}

// Inspect checks an edit against the exact figure read by the editor.
func (r RunTopology) Inspect(hash string, ops []settings.DefinitionEdit, effect *settings.DefinitionEdit) (resource.Checked, *resource.Failure) {
	if hash != r.Hash || r.Problem != "" {
		return resource.Checked{}, topologyChanged()
	}
	launch := r.state.Launch()
	return r.scope.CheckResource(resource.Inspection{Kind: domainplace.Definition, Place: launch.Layer.At(launch.Project), Name: launch.Definition.String(), Ops: ops, Effect: effect})
}

// Save writes only this run, never either layer of the definition.
func (r RunTopology) Save(hash string, ops []settings.DefinitionEdit, reset bool) (RunTopology, *resource.Failure) {
	if hash != r.Hash || (r.Problem != "" && !reset) {
		return r, topologyChanged()
	}
	launch := r.state.Launch()
	name, layer := launch.Definition.String(), launch.Layer.Layer()
	var def *definitionfile.File
	var saved staffingfile.Reading
	_, bad := resource.Save(hash, false, resource.SaveOperation{
		Read: func() (resource.File, *resource.Failure) { return r.File, nil },
		Edit: func(before resource.File) (string, *resource.Failure) {
			if reset {
				return r.base, nil
			}
			if len(ops) == 0 || slices.ContainsFunc(ops, func(op settings.DefinitionEdit) bool { return op.Kind == settings.OpSetDescription }) {
				return "", &resource.Failure{Text: i18n.T("web.prompt.check_names")}
			}
			return r.scope.ApplyEdit(r.Path, before, resource.Edit{Ops: ops})
		},
		Check: func(before resource.File, text string) *resource.Failure {
			cat := r.scope.Catalog.With(r.Path, text)
			var err error
			def, err = cat.Definition(name, layer)
			if reset {
				return nil
			}
			if err != nil {
				return &resource.Failure{Text: err.Error()}
			}
			return r.validate(cat, def, before, text)
		},
		Write: func(_ resource.File, text string) *resource.Failure {
			store, err := staffingfile.Open()
			if err == nil {
				saved, err = store.SaveTopology(r.state, hash, text)
			}
			if errors.Is(err, staffingfile.ErrTopologyChanged) {
				return topologyChanged()
			}
			if err != nil {
				return &resource.Failure{Internal: true, Text: err.Error()}
			}
			r.Text = text
			return nil
		},
	})
	if bad != nil {
		return r, bad
	}
	r.state = saved
	r.scope.Catalog = r.scope.Catalog.With(r.Path, r.Text)
	r.Hash = saved.TopologyHash(r.base)
	r.Definition, r.Problem, r.Modified = def, "", saved.Topology().Edited != ""
	return r, nil
}

func (r RunTopology) validate(cat *catalog.Catalog, def *definitionfile.File, before resource.File, text string) *resource.Failure {
	launch := r.state.Launch()
	ref := domainplace.DefinitionRef(launch.Layer.At(launch.Project), launch.Definition)
	if bad := r.scope.CheckUpdatedText(ref, resource.Main, before, text); bad != nil {
		return bad
	}
	resolved, err := BuildResolved(cat, launch.Project, def, r.state.Name().String())
	if err != nil {
		return &resource.Failure{Text: err.Error()}
	}
	for _, worker := range r.state.Workers() {
		for _, member := range resolved.Starts {
			if member.Name.String() == worker.Name {
				return &resource.Failure{Text: i18n.Tf("error.worker_exists", worker.Name)}
			}
		}
	}
	return nil
}
