package agentcli

import "github.com/aq2bq/hergy/internal/rexclient"

// RexProcessIdentity is a process observed in a Rex block.
type RexProcessIdentity = rexclient.ProcessIdentity

// RexProcesses are the process candidates Rex provides for a live pane.
type RexProcesses struct {
	Foreground RexProcessIdentity
	Child      RexProcessIdentity
	Ancestors  []RexProcessIdentity
}

// RexProgram names the native foreground program used to match Rex status reports.
// Drivers with a wrapped foreground, such as OpenCode, leave the name empty.
func (d Driver) RexProgram() string { return d.rexResume.nativeProgram }

// ResumeProcess selects the process whose command Rex may restore.
func (d Driver) ResumeProcess(bin string, candidates RexProcesses) RexProcessIdentity {
	if resume, ok := d.RexResume(); ok {
		return resume.SelectProcess(bin, candidates)
	}
	return selectNativeProcess(d.kind.String(), candidates)
}

func selectNativeProcess(program string, candidates RexProcesses) RexProcessIdentity {
	for _, candidate := range []RexProcessIdentity{candidates.Foreground, candidates.Child} {
		if candidate.PID > 0 && candidate.MatchesProgram(program) {
			return candidate
		}
	}
	return RexProcessIdentity{}
}
