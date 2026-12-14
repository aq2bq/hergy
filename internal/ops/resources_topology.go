package ops

import (
	"errors"
	"slices"

	"github.com/aq2bq/hergy/internal/definition"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/catalog"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/source"
)

// RunTopology is one reading of a running team's figure. A failed merge still
// has a version, so the person can explicitly return to the source definition.
type RunTopology struct {
	ResourceFile
	Definition *definition.Definition
	Modified   bool
	Problem    string
	scope      ResourceScope
	state      runningstate.State
	base       string
}

func topologyText(state runningstate.State, base string) (string, error) {
	change := state.Topology()
	if change.Edited == "" {
		return base, nil
	}
	return definition.MergeTopology(change.Base, change.Edited, base)
}

// runningCatalog is shared by CLI resolution and the activity and apply readers.
func runningCatalog(cat *catalog.Catalog, state runningstate.State) (*catalog.Catalog, error) {
	cat = catalogOfRun(cat, state.Launch())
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
func (s ResourceScope) OpenTopology(ref domainplace.Ref, team string, runs []PromptRun) (RunTopology, *ResourceFailure) {
	var out RunTopology
	name, err := domainname.ParseTeamName(team)
	if err != nil {
		return out, &ResourceFailure{Text: err.Error()}
	}
	missing := &ResourceFailure{Missing: true, Text: i18n.T("web.prompt.no_running")}
	if ref.Kind() != domainplace.Definition || !slices.ContainsFunc(runs, func(run PromptRun) bool {
		return run.Team.String() == team && run.Project.Compare(s.Catalog.Base()) == domainplace.Same
	}) {
		return out, missing
	}
	store, err := runningstate.Open()
	if err != nil {
		return out, &ResourceFailure{Internal: true, Text: err.Error()}
	}
	state, exists, err := store.Read(name)
	if err != nil {
		return out, &ResourceFailure{Internal: true, Text: err.Error()}
	}
	launch := state.Launch()
	layer := ref.Place().Layer()
	if !exists || launch.Definition.String() != ref.Name() || launch.Layer.Layer() != layer ||
		launch.Project.Compare(s.Catalog.Base()) != domainplace.Same ||
		launch.TeamYAML.Compare(s.Catalog.TeamPath(ref.Name(), layer)) != domainplace.Same {
		return out, missing
	}
	file, bad := s.ReadResource(ModelResource(ref), ResourceMain)
	if bad != nil {
		return out, bad
	}
	if !file.Exists {
		return out, missing
	}
	out = RunTopology{ResourceFile: file, scope: s, base: file.Text, state: state, Modified: state.Topology().Edited != ""}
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

func topologyChanged() *ResourceFailure {
	return &ResourceFailure{Status: 409, Text: i18n.T("web.prompt.definition_changed")}
}

// Inspect checks an edit against the exact figure read by the editor.
func (r RunTopology) Inspect(hash string, ops []definition.Op, effect *definition.Op) (ResourceChecked, *ResourceFailure) {
	if hash != r.Hash || r.Problem != "" {
		return ResourceChecked{}, topologyChanged()
	}
	launch := r.state.Launch()
	return r.scope.CheckResource(ResourceInspection{Kind: domainplace.Definition, Place: launch.Layer.At(launch.Project), Name: launch.Definition.String(), Ops: ops, Effect: effect})
}

// Save writes only this run, never either layer of the definition.
func (r RunTopology) Save(hash string, ops []definition.Op, reset bool) (RunTopology, *ResourceFailure) {
	if hash != r.Hash || (r.Problem != "" && !reset) {
		return r, topologyChanged()
	}
	launch := r.state.Launch()
	name, layer := launch.Definition.String(), launch.Layer.Layer()
	var def *definition.Definition
	var saved runningstate.State
	_, bad := saveResource(hash, false, resourceDefinition{
		read: func() (ResourceFile, *ResourceFailure) { return r.ResourceFile, nil },
		edit: func(before ResourceFile) (string, *ResourceFailure) {
			if reset {
				return r.base, nil
			}
			if len(ops) == 0 || slices.ContainsFunc(ops, func(op definition.Op) bool { return op.Kind == definition.OpSetDescription }) {
				return "", &ResourceFailure{Text: i18n.T("web.prompt.check_names")}
			}
			return r.scope.editResourceText(r.Path, before, ResourceEdit{Ops: ops})
		},
		check: func(before ResourceFile, text string) *ResourceFailure {
			cat := r.scope.Catalog.With(r.Path, text)
			var err error
			def, err = cat.Definition(name, layer)
			if reset {
				return nil
			}
			if err != nil {
				return &ResourceFailure{Text: err.Error()}
			}
			return r.validate(cat, def, before, text)
		},
		write: func(_ ResourceFile, text string) *ResourceFailure {
			store, err := runningstate.Open()
			if err == nil {
				saved, err = store.SaveTopology(r.state, hash, text)
			}
			if errors.Is(err, runningstate.ErrTopologyChanged) {
				return topologyChanged()
			}
			if err != nil {
				return &ResourceFailure{Internal: true, Text: err.Error()}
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

func (r RunTopology) validate(cat *catalog.Catalog, def *definition.Definition, before ResourceFile, text string) *ResourceFailure {
	launch := r.state.Launch()
	ref := domainplace.DefinitionRef(launch.Layer.At(launch.Project), launch.Definition)
	if bad := r.scope.checkResourceText(ref, ResourceMain, before, text); bad != nil {
		return bad
	}
	resolved, err := BuildResolved(cat, launch.Project, def, r.state.Name().String())
	if err != nil {
		return &ResourceFailure{Text: err.Error()}
	}
	for _, worker := range r.state.Workers() {
		for _, member := range resolved.Starts {
			if member.Name.String() == worker.Name {
				return &ResourceFailure{Text: i18n.Tf("error.worker_exists", worker.Name)}
			}
		}
	}
	return nil
}
