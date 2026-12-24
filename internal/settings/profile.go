package settings

import (
	"fmt"
	"regexp"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
)

// Profile is one engine choice, named, kept in a profiles.yaml.
type Profile struct {
	Name domainname.ProfileName
	Kind string
	Args []string
	Env  map[string]string
	Path string // the profiles.yaml it came from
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

// ProfileProblems reports all unresolved profile references in definition order.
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
