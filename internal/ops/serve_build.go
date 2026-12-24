package ops

import (
	"maps"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing"
	stafffile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

type serveBuildKey struct {
	view              *catalog.Catalog
	generation        staffing.LaunchRef
	topology          stafffile.Topology
	definition        domainname.DefinitionName
	project, teamYAML domainplace.Project
	layer             domainplace.Selection
	language          string
}

type serveBuild struct {
	key      serveBuildKey
	catalog  *catalog.Catalog
	resolved *Resolved
	inputs   *source.Dependencies
	drift    *serveDrift
}

func (a *Reader) buildReader(checks source.FileChecks) teamBuild {
	if _, ok := a.fileReader().(*source.Memo); !ok {
		return buildTeam
	}
	return func(cat *catalog.Catalog, entry staffingrex.Running) (*catalog.Catalog, *Resolved, error) {
		return a.readBuild(cat, entry, checks)
	}
}

func (a *Reader) readBuild(view *catalog.Catalog, entry staffingrex.Running, checks source.FileChecks) (*catalog.Catalog, *Resolved, error) {
	a.buildsMu.Lock()
	defer a.buildsMu.Unlock()
	state := entry.State
	launch := state.Launch()
	key := serveBuildKey{view: view, generation: state.Generation(), topology: state.Topology(),
		definition: launch.Definition, project: launch.Project, teamYAML: launch.TeamYAML,
		layer: launch.Layer, language: i18n.HandedLanguage()}
	if known := a.builds[state.Name()]; known.key == key && known.inputs.Current(checks) {
		return known.catalog, known.resolved, nil
	}
	cat := catalogOfRun(view, launch)
	tracked, deps := cat.Track()
	resolved, err := buildFromRun(tracked, state)
	if err != nil {
		delete(a.builds, state.Name())
		return cat, resolved, err
	}
	if a.builds == nil {
		a.builds = make(map[domainname.TeamName]serveBuild)
	}
	a.builds[state.Name()] = serveBuild{key: key, catalog: cat, resolved: resolved, inputs: deps}
	return cat, resolved, nil
}

func (a *Reader) pruneBuilds(read session) {
	if read.Err != nil {
		return
	}
	a.buildsMu.Lock()
	defer a.buildsMu.Unlock()
	maps.DeleteFunc(a.builds, func(team domainname.TeamName, _ serveBuild) bool {
		_, found := read.ByTeam[team.String()]
		return !found
	})
}

type serveDrift struct {
	state  stafffile.Reading
	inputs *source.Dependencies
	value  deliveryDrift
}

func (a *Reader) readDrift(running RunningTeam, checks source.FileChecks) deliveryDrift {
	a.buildsMu.Lock()
	defer a.buildsMu.Unlock()
	name := running.state.Name()
	known := a.builds[name]
	if known.resolved != running.Built {
		return compareDelivery(running, running.Catalog)
	}
	if known.drift != nil && known.drift.state.SameReading(running.state) && known.drift.inputs.Current(checks) {
		return known.drift.value
	}
	cat, deps := running.Catalog.Track()
	drift := compareDelivery(running, cat)
	known.drift = &serveDrift{state: running.state, inputs: deps, value: drift}
	a.builds[name] = known
	return drift
}
