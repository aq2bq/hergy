package app

import (
	"time"
)

func judgeRead(one RunningInstance, read session, now time.Time) judgedInstance {
	return judgeOf(one, read.forRun(one.state), now)
}
