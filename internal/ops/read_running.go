package ops

import (
	"time"
)

type runningTeam = RunningTeam
type projectView = ProjectView

func readVisibleTeams(views []projectView, read session, lenient bool) []runningTeam {
	return readRunningTeamsIn(views, read, lenient)
}

func judgeRead(one runningTeam, read session, now time.Time) judgedTeam {
	return judgeOf(one, read.forRun(one.state), now)
}
