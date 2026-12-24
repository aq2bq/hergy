package app

import (
	"time"
)

func judgeRead(one RunningTeam, read session, now time.Time) judgedTeam {
	return judgeOf(one, read.forRun(one.state), now)
}
