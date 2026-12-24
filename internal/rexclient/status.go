package rexclient

// Status distinguishes Rex program reports, including missing and unknown values.
//
//hergy:observation staffing/rexadapter/MemberReadiness for Staffing member observations
//hergy:observation turntaking/rexadapter/readiness for turn-taking pane observations
//hergy:observation recovery/rexadapter/ReadinessReport for recovery observations
type Status uint8

// The reported states are shared by program_status and the agent status feed.
const (
	StatusAbsent Status = iota
	StatusUnknown
	StatusWorking
	StatusBlocked
	StatusIdle
	StatusDone
	StatusError
)

// ParseStatus interprets a reported state without modifying its wire spelling.
func ParseStatus(state string) Status {
	switch state {
	case "":
		return StatusAbsent
	case "working":
		return StatusWorking
	case "blocked":
		return StatusBlocked
	case "idle":
		return StatusIdle
	case "done":
		return StatusDone
	case "error":
		return StatusError
	default:
		return StatusUnknown
	}
}

// Status interprets the raw program status.
func (p ProgramStatus) Status() Status { return ParseStatus(p.State) }
