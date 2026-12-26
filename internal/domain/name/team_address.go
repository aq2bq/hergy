package name

import (
	"fmt"
	"strings"
)

// TeamAddress names a team instance's entry member or an explicit member.
type TeamAddress struct {
	Instance InstanceName
	Member   MemberName
}

// ParseTeamAddress reads @instance or @instance/member.
func ParseTeamAddress(text string) (TeamAddress, error) {
	raw, ok := strings.CutPrefix(text, "@")
	if !ok {
		return TeamAddress{}, fmt.Errorf("expected a team address, got %q", text)
	}
	instance, member, explicit := strings.Cut(raw, "/")
	team, err := ParseInstanceName(instance)
	if err != nil {
		return TeamAddress{}, err
	}
	address := TeamAddress{Instance: team}
	if explicit {
		address.Member, err = ParseMemberName(member)
		if err != nil {
			return TeamAddress{}, err
		}
	}
	return address, nil
}

func (a TeamAddress) String() string {
	if a.Instance == (InstanceName{}) {
		return ""
	}
	if a.Member != (MemberName{}) {
		return "@" + a.Instance.String() + "/" + a.Member.String()
	}
	return "@" + a.Instance.String()
}

func (a TeamAddress) MarshalText() ([]byte, error) { return []byte(a.String()), nil }

func (a *TeamAddress) UnmarshalText(text []byte) error {
	if len(text) == 0 {
		*a = TeamAddress{}
		return nil
	}
	parsed, err := ParseTeamAddress(string(text))
	if err == nil {
		*a = parsed
	}
	return err
}
