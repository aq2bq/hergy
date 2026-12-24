package ops

import (
	"strings"

	"github.com/aq2bq/hergy/internal/activity"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/screenlog"
	"github.com/aq2bq/hergy/internal/ops/internal/turns"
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

type turnHolderKind uint8

const (
	turnHeldByAgent turnHolderKind = iota
	turnHeldByAskedAgent
	turnHeldByHuman
)

type turnMeaning struct {
	kind              turnHolderKind
	holder, from, why string
	fromHuman         bool
	waits             []string
}

func meaningOfTurn(st *turns.State) (turnMeaning, bool) {
	if st == nil || st.Since.IsZero() {
		return turnMeaning{}, false
	}
	turn := turnMeaning{
		holder: st.Holder, from: st.From, fromHuman: st.From == turns.Human,
		waits: st.Waits(),
	}
	switch {
	case st.Holder == turns.Human:
		turn.kind, turn.why = turnHeldByHuman, st.Why
	case st.Asked[st.Holder].Seq != 0:
		turn.kind = turnHeldByAskedAgent
	default:
		turn.kind = turnHeldByAgent
	}
	return turn, true
}

// reasonText is the explanation Activity and Status append when the human holds the turn.
func (turn turnMeaning) reasonText() string {
	if turn.why == "" {
		return ""
	}
	return i18n.T("status.turn_why_" + turn.why)
}

func (turn turnMeaning) waitsText() string {
	return strings.Join(turn.waits, i18n.T("list.separator"))
}
