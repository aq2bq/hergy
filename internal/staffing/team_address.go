package staffing

import (
	"fmt"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/name"
)

// TeamAddress names a team instance's entry member or an explicit member.
type TeamAddress struct {
	Instance name.InstanceName
	Member   name.MemberName
}

func (a TeamAddress) String() string {
	if a.Instance == (name.InstanceName{}) {
		return ""
	}
	if a.Member != (name.MemberName{}) {
		return "@" + a.Instance.String() + "/" + a.Member.String()
	}
	return "@" + a.Instance.String()
}

// MarshalText stores the @ address spelling.
func (a TeamAddress) MarshalText() ([]byte, error) { return []byte(a.String()), nil }

// UnmarshalText reads @instance or @instance/member. An empty value denotes absence.
func (a *TeamAddress) UnmarshalText(text []byte) error {
	if len(text) == 0 {
		*a = TeamAddress{}
		return nil
	}
	raw, ok := strings.CutPrefix(string(text), "@")
	if !ok {
		return fmt.Errorf("expected a team address, got %q", text)
	}
	instance, member, explicit := strings.Cut(raw, "/")
	team, err := name.ParseInstanceName(instance)
	if err != nil {
		return err
	}
	address := TeamAddress{Instance: team}
	if explicit {
		address.Member, err = name.ParseMemberName(member)
		if err != nil {
			return err
		}
	}
	*a = address
	return nil
}
