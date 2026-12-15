package example

import (
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/ops/internal/host"
)

func allowed(team host.RexTeam, member name.HerdrName) (host.ResumeChoice, error) {
	return team.ChosenResume(member)
}

func forbidden(team *host.HerdrTeam, member name.HerdrName) (host.ResumeChoice, error) {
	return team.ChosenResume(member)
}
