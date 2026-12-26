package prompt

import (
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/settings/templatefile"
)

// Bootstrap is the configured name, profile, and prompt for starting one member.
type Bootstrap struct {
	Agent   domainname.AgentName
	Profile settings.Profile
	*Built
}

// MemberBootstrap checks the Settings that a member needs before it can start.
func MemberBootstrap(def *templatefile.File, index int, run Run, profiles map[string]settings.Profile) (Bootstrap, error) {
	node := &def.Graph.Members[index]
	if err := catalog.RoleNameProblem(node.Role); err != nil {
		return Bootstrap{}, err
	}
	agent, err := run.Instance.MemberTarget(node.Name)
	if err != nil {
		return Bootstrap{}, i18n.Errorf("error.agent_name_pattern", run.Instance.Member(node.Name))
	}
	built, err := Member(def, node, run)
	if err != nil {
		return Bootstrap{}, err
	}
	profile, problem := def.Graph.MemberProfile(index, profiles)
	if problem != nil {
		return Bootstrap{}, i18n.Errorf(problem.Key, problem.Args...)
	}
	return Bootstrap{Agent: agent, Profile: profile, Built: built}, nil
}
