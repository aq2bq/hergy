package ops

import (
	"context"
	"time"
)

func stopPause(ctx context.Context, pause func(time.Duration)) func(time.Duration) {
	if pause != nil {
		return pause
	}
	return func(step time.Duration) {
		timer := time.NewTimer(step)
		defer timer.Stop()
		select {
		case <-ctx.Done():
		case <-timer.C:
		}
	}
}
