package staffing

import "time"

// StatusReport describes a status observation from an eligible reporter.
type StatusReport struct {
	Readiness     MemberReadiness
	ReportedError bool
	Updated       time.Time
}

// PreferredStatusReport selects the most urgent report and breaks ties by
// recency, retaining the first report when both are equal.
func PreferredStatusReport(reports []StatusReport) int {
	best := -1
	var current StatusReport
	for i, report := range reports {
		if report.priority() > current.priority() ||
			(report.priority() == current.priority() && report.Updated.After(current.Updated)) {
			best, current = i, report
		}
	}
	return best
}

func (r StatusReport) priority() int {
	switch {
	case r.Readiness == MemberWaitingForPermission:
		return 4
	case r.Readiness == MemberWorking:
		return 3
	case r.ReportedError:
		return 2
	case r.Readiness == MemberStopped:
		return 1
	default:
		return 0
	}
}
