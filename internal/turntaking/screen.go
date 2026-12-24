package turntaking

import "time"

// ScreenReading is the last observed content and when it changed.
type ScreenReading struct {
	Hash string
	At   time.Time
}

// ObserveScreen reports a new baseline or the unchanged time of a live,
// working screen. An unreadable screen preserves the previous baseline.
func (prior ScreenReading) ObserveScreen(hash string, live bool, readiness Readiness, now time.Time) (ScreenReading, *int) {
	if hash == "" {
		return prior, nil
	}
	if hash != prior.Hash {
		return ScreenReading{Hash: hash, At: now}, nil
	}
	if !live || readiness != Working {
		return prior, nil
	}
	minutes := int(now.Sub(prior.At).Minutes())
	return prior, &minutes
}
