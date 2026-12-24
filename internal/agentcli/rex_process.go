package agentcli

import "path/filepath"

// RexProcessIdentity is a process observed in a Rex block.
type RexProcessIdentity struct {
	PID   int
	Name  string
	Argv0 string
	Path  string
	Cwd   string
}

// RexProcesses are the process candidates Rex provides for a live pane.
type RexProcesses struct {
	Foreground RexProcessIdentity
	Child      RexProcessIdentity
	Ancestors  []RexProcessIdentity
}

// ResumeProcess selects the process whose command Rex may restore.
func (d Driver) ResumeProcess(bin string, candidates RexProcesses) RexProcessIdentity {
	if resume, ok := d.RexResume(); ok {
		return resume.SelectProcess(bin, candidates)
	}
	return selectNativeProcess(d.kind.String(), candidates)
}

func selectNativeProcess(program string, candidates RexProcesses) RexProcessIdentity {
	for _, candidate := range []RexProcessIdentity{candidates.Foreground, candidates.Child} {
		if candidate.PID > 0 && (candidate.Name == program || filepath.Base(candidate.Argv0) == program) {
			return candidate
		}
	}
	return RexProcessIdentity{}
}
