// Package selection resolves command words against existing names and observations.
package selection

import (
	"errors"
	"strings"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
)

// Input is an unresolved command word. Parsing does not assign it model meaning.
type Input struct{ raw string }

// Unresolved keeps a word until its operation can resolve it.
func Unresolved(raw string) Input { return Input{raw: raw} }

func (w Input) String() string { return w.raw }

// TemplateName resolves a definition command's word without narrowing the
// names of existing directories. New names are checked separately by new.
func (w Input) TemplateName() domainname.TemplateName {
	n, _ := domainname.ParseTemplateName(w.raw)
	return n
}

// ResolveInstance selects an observed running team. A pane may supply an inferred
// team only when the command omitted its own word.
func (w Input) ResolveInstance(teams []domainname.InstanceRef, inferred domainname.Seen) (domainname.InstanceRef, error) {
	raw := w.raw
	if raw == "" {
		raw = inferred.String()
	}
	if raw != "" {
		for _, team := range teams {
			if team.String() == raw {
				return team, nil
			}
		}
		return domainname.InstanceRef{}, errors.New(i18n.Tf("error.team_not_running", raw) + "\n" + i18n.Tf("next", "status"))
	}
	switch len(teams) {
	case 1:
		return teams[0], nil
	case 0:
		return domainname.InstanceRef{}, i18n.Errorf("error.no_running_teams")
	default:
		names := make([]string, len(teams))
		for i, team := range teams {
			names[i] = team.String()
		}
		return domainname.InstanceRef{}, errors.New(i18n.Tf("error.need_running_team", strings.Join(names, i18n.T("list.separator"))) + "\n" + i18n.Tf("next", "status"))
	}
}
