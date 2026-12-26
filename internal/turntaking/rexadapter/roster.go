package rexadapter

import (
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
)

// Target uses the witnessed name before building a target from the template
// or worker spelling. An invalid orphan follows the absent-recipient path.
func Target(teamInstance domainname.InstanceName, witnessed domainname.Seen, member domainname.MemberName, short string) (domainname.Target, error) {
	if witnessed.String() != "" {
		return witnessed, nil
	}
	if target, err := teamInstance.Member(member); err == nil {
		return target, nil
	}
	if worker, err := domainname.ParseWorkerName(short); err == nil {
		if target, err := teamInstance.Worker(worker); err == nil {
			return target, nil
		}
	}
	return nil, i18n.Errorf("error.no_member", short)
}
