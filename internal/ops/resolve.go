// Package ops owns operations shared by the CLI and screens.
package ops

import (
	"context"
	"maps"
	"os"
	"slices"
	"strings"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/settings/environment"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	target "github.com/aq2bq/hergy/internal/selection"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/settings/definitionfile"
	"github.com/aq2bq/hergy/internal/settings/prompt"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

// ResolvedTeam is the selected identity and its definition.
type ResolvedTeam struct {
	Name       domainname.TeamRef
	Definition *definitionfile.File
}

// Resolved is one team definition read for a command: the team (the definition
// and the name it runs under), the members as starts, and where the values came
// from.
// ResolvedTeam is a definition and the identity under which it runs.
type Resolved struct {
	generation   staffing.LaunchRef
	Project      domainplace.Project
	Team         ResolvedTeam
	Starts       []staffing.MemberStart
	Profiles     map[string]settings.Profile
	ProfilesYAML string
}

// ReadDefinition reads a team definition by name (up, show) and builds its
// members. layer forces one layer; empty is the one way, local first. runName
// names the team at run time; empty means the definition name.
func ReadDefinition(cat *catalog.Catalog, base domainplace.Project, name, runName string) (*Resolved, error) {
	def, err := cat.Definition(name, "")
	if err != nil {
		return nil, err
	}
	if runName == "" {
		runName = def.Name.String()
	}
	return BuildResolved(cat, base, def, runName)
}

// BuildResolved builds the running members of one definition under a team name.
// The prompt reads the rule files from disk: a screen's check reads its edited
// text through its own catalog, not through this.
func BuildResolved(cat *catalog.Catalog, base domainplace.Project, def *definitionfile.File, runName string) (*Resolved, error) {
	profiles, profilesYAML, err := cat.Profiles()
	if err != nil {
		return nil, err
	}
	starts, err := startsOf(cat, def, runName, base, profiles, cat.Reader())
	if err != nil {
		return nil, err
	}
	model, _ := domainname.ParseTeamName(runName)
	return &Resolved{
		Project:      base,
		Team:         ResolvedTeam{Name: model.Ref(), Definition: def},
		Starts:       starts,
		Profiles:     profiles,
		ProfilesYAML: profilesYAML,
	}, nil
}

// executable is the hergy binary a member's prompt names in its hire command:
// this process's own path, or "hergy" when it cannot be read. The launch record
// keeps it, so a prompt rebuilt later names the same binary (C9).
func executable() string {
	path, err := os.Executable()
	if err != nil || path == "" {
		return "hergy"
	}
	return path
}

// startsOf builds the running members: the frame of each member, the engine its
// profile names, and the prompt hergy hands it (a projection of the definition
// and the catalog).
func startsOf(cat *catalog.Catalog, def *definitionfile.File, runName string, base domainplace.Project, profiles map[string]settings.Profile, reader source.Reader) ([]staffing.MemberStart, error) {
	d, _ := domainname.ParseDefinitionName(runName)
	names := domainname.DefinitionNames(d)
	if model, err := d.Team(); err == nil {
		names = domainname.RunningNames(model.Ref())
	}
	run := prompt.Run{Team: names, Executable: executable(), Base: base, Reader: reader, Sources: cat, Display: cat.Display}
	starts := make([]staffing.MemberStart, 0, len(def.Graph.Members))
	for i := range def.Graph.Members {
		node := &def.Graph.Members[i]
		input, err := prompt.MemberBootstrap(def, i, run, profiles)
		if err != nil {
			return nil, err
		}

		starts = append(starts, staffing.MemberStart{
			Name:      input.Agent,
			Short:     node.Name.Short(),
			Role:      node.Role,
			Profile:   node.Profile,
			Kind:      agentkind.FromProfile(input.Profile.Kind),
			Args:      input.Profile.Args,
			Env:       staffing.PaneEnv(input.Profile.Env, input.Agent.String()),
			Cwd:       node.Cwd,
			Prompt:    input.Text,
			Segments:  input.Segments,
			RoleDoc:   input.Role,
			HasRole:   input.HasRole,
			Read:      input.Read,
			Documents: input.Documents,
			Workers:   def.Graph.WorkersFor(node.Name.String()),
			Turns:     turnsOf(def, node.Name.String()),
		})
		wireStart(&starts[len(starts)-1], runName)
	}
	return starts, nil
}

// turnsOf projects definition destinations to the short names used by Staffing.
func turnsOf(def *definitionfile.File, member string) []string {
	var out []string
	for _, to := range def.Graph.DefinedDestinations(member) {
		out = append(out, to.String())
	}
	return out
}

// Member finds a starter by full or short name.
func (r *Resolved) Member(name string) (*staffing.MemberStart, error) {
	if start, ok := staffing.FindMemberStart(r.Starts, name); ok {
		return start, nil
	}
	return nil, i18n.Errorf("error.no_member", name)
}

// SelectStarts returns every member, or only the named one.
func (r *Resolved) SelectStarts(name string) ([]staffing.MemberStart, error) {
	if name == "" {
		return r.Starts, nil
	}
	member, err := r.Member(name)
	if err != nil {
		return nil, err
	}
	return []staffing.MemberStart{*member}, nil
}

// DescriptionLine is the description as one line. It is required, so it is
// never empty for a definition that read. Only the places a person picks or
// reads a definition print it (hergy show and the screens): a team command's
// header leaves it out (d-5f55).
func (r *Resolved) DescriptionLine() string {
	line, _, _ := strings.Cut(r.Team.Definition.Description, "\n")
	return strings.TrimSpace(line)
}

// UsesProfiles reports whether any member reads a named profile, so the caller
// shows profiles.yaml only when it is actually in effect.
func (r *Resolved) UsesProfiles() bool {
	return r.ProfilesYAML != "" && (len(r.Starts) > 0 || len(r.Team.Definition.Graph.Workers) > 0)
}

// ModelTeamName is the boundary from the existing operation read model to a
// checked name. A resolved team's starts have already passed the checked member constructors.
func (r *Resolved) ModelTeamName() domainname.TeamName {
	model, _ := r.Team.Name.Model()
	return model
}

// resolveTeam finds a running team by its team name (down, status, refresh,
// reprompt, hire) and builds the team definition it was booted from. An empty
// name picks the one running team, or stops and names the candidates.
func resolveTeam(cat *catalog.Catalog, base domainplace.Project, word target.Input) (*Resolved, error) {
	read := discoverSession(context.Background(), word.String())
	if read.Err != nil {
		return nil, read.Err
	}
	running := read.Runs
	inferred := currentTeamHint(read)
	names := make([]domainname.TeamRef, len(running))
	for i, one := range running {
		names[i] = one.Team
	}
	selected, err := word.ResolveTeam(names, inferred)
	if err != nil {
		return nil, err
	}
	chosen, _ := staffingrex.FindRunning(running, selected.String())
	return buildRunning(cat, base, chosen)
}

// teamOfAgent is the running team an agent's agent name belongs to, or "".
func teamOfAgent(running []staffingrex.Running, agentName domainname.Seen) domainname.Seen {
	known := make([]domainname.Seen, len(running))
	for i, one := range running {
		known[i] = one.Team.Observation()
	}
	teamName, _, ok := domainname.Resolve(agentName, known)
	if !ok {
		return domainname.Seen{}
	}
	return teamName
}

// resolveTeamDry uses registered state without reading Rex. An explicit
// definition name with no registered run remains available for dry planning.
func resolveTeamDry(cat *catalog.Catalog, base domainplace.Project, word target.Input) (*Resolved, error) {
	recorded := recordedDefinitions(base)
	name := word.String()
	if name == "" {
		if len(recorded) != 1 {
			return nil, dryTeamError(recorded)
		}
		name = slices.Sorted(maps.Keys(recorded))[0]
	}
	for _, state := range currentTeamStates() {
		if state.Name().String() == name && state.Launch().Project.Compare(base) == domainplace.Same {
			return buildRunning(cat, base, staffingrex.Running{Team: state.Name().Ref(), Definition: state.Launch().Definition.String(), Project: state.Launch().Project, State: state})
		}
	}
	definition := name
	if one, ok := recorded[name]; ok {
		definition = one
	}
	def, err := cat.Definition(definition, "")
	if err != nil {
		return nil, err
	}
	return BuildResolved(cat, base, def, name)
}

// recordedDefinitions is the newest launch of each team name this project has
// had, from this machine's launch record: the team name and the team definition
// it stood on. It reads the record, not Rex, which is what a --dry plan has to
// stand on; a record from another project is not this plan's.
func recordedDefinitions(base domainplace.Project) map[string]string {
	out := map[string]string{}
	for _, state := range currentTeamStates() {
		launch := state.Launch()
		if launch.Project.Compare(base) == domainplace.Same {
			out[state.Name().String()] = launch.Definition.String()
		}
	}
	return out
}

// dryTeamError is the sentence a --dry with no team name stops on: it names the
// teams this project's launch record holds, so a person can pick one without
// Rex.
func dryTeamError(recorded map[string]string) error {
	if len(recorded) == 0 {
		return i18n.Errorf("error.dry_team_needed")
	}
	names := slices.Sorted(maps.Keys(recorded))
	return i18n.Errorf("error.dry_team_candidates", strings.Join(names, i18n.T("list.separator")))
}

// buildRunning resolves one running team's definition and builds the members
// under the team's run name.
func buildRunning(cat *catalog.Catalog, base domainplace.Project, running staffingrex.Running) (*Resolved, error) {
	return buildRunningIn(cat, base, running, "")
}

// buildRunningIn uses only the registered project's definition, layer and path.
func buildRunningIn(cat *catalog.Catalog, _ domainplace.Project, running staffingrex.Running, _ string) (*Resolved, error) {
	state := running.State
	if state.Name().String() == "" {
		store, err := staffingfile.Open()
		if err != nil {
			return nil, err
		}
		name, ok := running.Team.Model()
		if !ok {
			return nil, i18n.Errorf("error.no_running_teams")
		}
		var exists bool
		state, exists, err = store.Read(name)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, i18n.Errorf("error.no_running_teams")
		}
	}
	return buildFromRun(catalogOfRun(cat, state.Launch()), state)
}

func buildFromRun(cat *catalog.Catalog, state staffingfile.Reading) (*Resolved, error) {
	launch := state.Launch()
	cat, err := topologyCatalog(cat, state)
	if err != nil {
		return nil, err
	}
	def, err := cat.Definition(launch.Definition.String(), launch.Layer.String())
	if err != nil {
		return nil, err
	}
	if def.TeamYAML.Project().Compare(launch.TeamYAML) != domainplace.Same {
		return nil, catalog.ErrNotFound
	}
	r, err := BuildResolved(cat, launch.Project, def, state.Name().String())
	if r != nil {
		r.generation = state.Generation()
	}
	return r, err
}

func catalogOfRun(cat *catalog.Catalog, launch staffingfile.LaunchInputs) *catalog.Catalog {
	return environment.CatalogForRegistration(cat, launch.Project, launch.Definition.String(), launch.Layer, launch.TeamYAML)
}

// currentTeamStates reads this machine's active run registrations. History is
// not a fallback when state is missing or unavailable.
func currentTeamStates() []staffingfile.Reading {
	store, err := staffingfile.Open()
	if err != nil {
		return nil
	}
	states, err := store.List()
	if err != nil {
		return nil
	}
	return states
}
