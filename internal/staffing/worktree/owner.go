package worktree

import (
	"time"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

// LeftoverOwner identifies the team instance or worker and its time in the current
// run. Without readable state, worktrees are listed without a time cutoff.
type LeftoverOwner struct {
	Name  string
	Since time.Time
	Known bool
	// Hired says the time is when the worker was hired, not when a team instance started.
	Hired bool
}

// InstanceOwner reads the current run's start time.
func InstanceOwner(projectRoot domainplace.Project, teamName string) LeftoverOwner {
	since, known := staffingfile.InstanceStartedAt(projectRoot, teamName)
	return LeftoverOwner{Name: teamName, Since: since, Known: known}
}

// WorkerOwner reads the worker's hire time in the current run.
func WorkerOwner(projectRoot domainplace.Project, teamName, agentName string) LeftoverOwner {
	since, known := staffingfile.WorkerHiredAt(projectRoot, teamName, agentName)
	return LeftoverOwner{Name: agentName, Since: since, Known: known, Hired: true}
}
