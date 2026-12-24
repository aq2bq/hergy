package turntaking

// HolderKind supplies the interpretation shared by status and activity.
type HolderKind uint8

// Holder kinds distinguish an outside holder and a member with or without a question.
const (
	// MemberHolding indicates a member has the turn with no pending question.
	MemberHolding HolderKind = iota
	AskedMemberHolding
	OutsideHolding
)

// Meaning is the turn data the status and activity renderers need.
type Meaning struct {
	Kind              HolderKind
	Holder, From, Why string
	FromOutside       bool
	Waits             []string
}

// Meaning interprets a saved or projected display reading.
func (s LegacyState) Meaning() (Meaning, bool) {
	if s.Since.IsZero() {
		return Meaning{}, false
	}
	view := Meaning{Holder: s.Holder, From: s.From, FromOutside: s.From == "human", Waits: s.Waits()}
	switch {
	case s.Holder == "human":
		view.Kind, view.Why = OutsideHolding, s.Why
	case s.Asked[s.Holder].Seq != 0:
		view.Kind = AskedMemberHolding
	}
	return view, true
}

// JudgeActivity applies the turn-related priority after live observations
// have identified working and permission-blocked agents.
func JudgeActivity(blocked, working, watching, outsideHolding bool) TeamActivity {
	switch {
	case blocked:
		return WaitingAnswer
	case watching && outsideHolding:
		return WaitingTurn
	case working:
		return TeamWorking
	default:
		return Stalled
	}
}
