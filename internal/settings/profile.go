package settings

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/agentmodel"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
)

// Profile is one engine choice, named, kept in a profiles.yaml.
type Profile struct {
	Name          domainname.ProfileName
	Kind          string
	ModelSettings agentmodel.Settings
	Args          []string
	Env           map[string]string
	Path          string // the profiles.yaml it came from
}

// MemberProfile resolves the profile named by the member at index.
func (g *Graph) MemberProfile(index int, profiles map[string]Profile) (Profile, *Problem) {
	name := g.Members[index].Profile
	if value, ok := profiles[name]; ok {
		return value, nil
	}
	label := fmt.Sprintf("members[%d]", index)
	return Profile{}, &Problem{
		Sev:   Error,
		Field: label + ".profile",
		Key:   "error.no_profile",
		Args:  []any{label, name},
	}
}

// ProfileProblems checks that every member and worker names a profile that
// exists in the effective settings.
func (g *Graph) ProfileProblems(profiles map[string]Profile) []Problem {
	var out []Problem
	for i := range g.Members {
		if _, problem := g.MemberProfile(i, profiles); problem != nil {
			out = append(out, *problem)
		}
	}
	for i, worker := range g.Workers {
		if _, ok := profiles[worker.Profile]; !ok {
			label := fmt.Sprintf("workers[%d]", i)
			out = append(out, Problem{
				Sev:   Error,
				Field: label,
				Key:   "error.workers_no_profile",
				Args:  []any{label, worker.Profile},
			})
		}
	}
	return out
}

var agentKind = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

// ValidAgentKind reports whether a kind can appear in a profile.
func ValidAgentKind(kind string) bool { return agentKind.MatchString(kind) }

// ActorEnv is reserved for the actor supplied when an agent is started.
const ActorEnv = "GY_ACTOR"

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ValidEnvName checks the name of a variable configured by a profile.
func ValidEnvName(name string) bool { return envName.MatchString(name) }

// ValidArgument reports whether a string can be used as a process argument.
func ValidArgument(value string) bool { return !strings.ContainsRune(value, 0) }

// EnvPair is one environment variable as the file writes it: the order of the
// file is kept, so a screen shows the pairs in the order a person wrote them.
type EnvPair struct {
	Key   string
	Value string
}

// ProfileDraft is one profile as a screen holds it before it is written.
type ProfileDraft struct {
	Name          string
	Kind          string
	ModelSettings agentmodel.Settings
	Args          []string
	Env           []EnvPair
}

// ProfileDraftProblems checks the settings fields of a profile and its name
// against the other profiles in the same file.
func ProfileDraftProblems(draft ProfileDraft, nameTaken bool) []Problem {
	label := "profiles." + draft.Name
	var out []Problem
	add := func(sev Severity, field, key string, args ...any) {
		out = append(out, Problem{Sev: sev, Field: field, Key: key, Args: args})
	}
	if _, err := domainname.ParseProfileName(draft.Name); err != nil {
		add(Error, "name", "error.profile_name_pattern", label)
	} else if nameTaken {
		add(Error, "name", "error.edit_profile_twice", draft.Name)
	}
	if draft.Kind != "" && draft.Name == draft.Kind {
		add(Warning, "name", "validate.profile_named_after_kind", draft.Name)
	}
	if !ValidAgentKind(draft.Kind) {
		add(Error, "kind", "error.not_plain_kind", label+".kind")
	}
	for i, arg := range draft.Args {
		if !ValidArgument(arg) {
			add(Error, fmt.Sprintf("args.%d", i), "error.arg_nul", label+".args", i)
		}
	}
	seen := map[string]bool{}
	for i, pair := range draft.Env {
		field := fmt.Sprintf("env.%d", i)
		switch {
		case !ValidEnvName(pair.Key):
			add(Error, field+".key", "error.not_variable_name", label+".env", pair.Key)
		case seen[pair.Key]:
			add(Error, field+".key", "error.env_key_twice", label, pair.Key)
		}
		seen[pair.Key] = true
		if pair.Key == ActorEnv {
			add(Warning, field+".key", "validate.profile_env_actor", draft.Name)
		}
	}
	return out
}
