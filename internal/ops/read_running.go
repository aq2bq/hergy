package ops

import (
	"time"
)

type runningTeam = RunningTeam

func judgeRead(one runningTeam, read session, now time.Time) judgedTeam {
	return judgeOf(one, read.forRun(one.state), now)
}
