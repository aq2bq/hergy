package app

import (
	"github.com/aq2bq/hergy/internal/activity"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/statefile"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

// judgedTeam keeps the badge and turn line on the same reading of the file.
type judgedTeam struct {
	activity.Team
	turn *turntaking.DisplayReading
}

func readTeamTurn(name domainname.Seen, watching bool) (*turntaking.DisplayReading, bool) {
	if !watching {
		return nil, false
	}
	dir, err := statefile.DefaultDir()
	if err != nil {
		return nil, watching
	}
	st, _ := turnfile.ReadDisplay(turnfile.Path(dir, name.String()))
	return st, watching
}
