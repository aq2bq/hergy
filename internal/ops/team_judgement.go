package ops

import (
	"strings"

	"github.com/aq2bq/hergy/internal/activity"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/screenlog"
	"github.com/aq2bq/hergy/internal/ops/internal/turns"
	"github.com/aq2bq/hergy/internal/turntaking"
)

// judgedTeam keeps the badge and turn line on the same reading of the file.
type judgedTeam struct {
	activity.Team
	turn *turns.State
}

func readTeamTurn(name domainname.Seen, watching bool) (*turns.State, bool) {
	if !watching {
		return nil, false
	}
	dir, err := screenlog.DefaultDir()
	if err != nil {
		return nil, watching
	}
	st, _ := turns.Lookup(turns.Path(dir, name.String()))
	return st, watching
}

func turnInput(st *turns.State) *activity.Turn {
	if st == nil {
		return nil
	}
	return &activity.Turn{Holder: st.Holder, From: st.From, Since: st.Since}
}

const (
	turnHeldByAskedAgent = turntaking.AskedMemberHolding
	turnHeldByHuman      = turntaking.OutsideHolding
)

type turnMeaning struct{ turntaking.Meaning }

func meaningOfTurn(st *turns.State) (turnMeaning, bool) {
	if st == nil {
		return turnMeaning{}, false
	}
	view, ok := st.Meaning()
	return turnMeaning{view}, ok
}

// reasonText is the explanation Activity and Status append when the human holds the turn.
func (turn turnMeaning) reasonText() string {
	if turn.Why == "" {
		return ""
	}
	return i18n.T("status.turn_why_" + turn.Why)
}

func (turn turnMeaning) waitsText() string {
	return strings.Join(turn.Waits, i18n.T("list.separator"))
}
