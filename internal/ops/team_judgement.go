package ops

import (
	"strings"

	"github.com/aq2bq/hergy/internal/activity"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/turns"
	"github.com/aq2bq/hergy/internal/screenlog"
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
	dir, err := screenlog.DefaultDir()
	if err != nil {
		return nil, watching
	}
	st, _ := turnfile.ReadDisplay(turns.Path(dir, name.String()))
	return st, watching
}

// turnReasonText is the explanation Activity and Status append when the human holds the turn.
func turnReasonText(reason string) string {
	if reason == "" {
		return ""
	}
	return i18n.T("status.turn_why_" + reason)
}

func turnWaitsText(waits []string) string {
	return strings.Join(waits, i18n.T("list.separator"))
}
