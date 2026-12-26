package staffing

// StartFailure is a start that stopped partway: the member Rex refused, the
// members that had started before it, what hergy left in Rex, and Rex's own
// reason in words (d-5f02). A failure before any member is asked for has an
// empty Member.
type StartFailure struct {
	Member  string
	Started []string
	// Tab is the team instance tab's label, and Panes how many panes were made.
	Tab    string
	Panes  int
	Reason string
}
