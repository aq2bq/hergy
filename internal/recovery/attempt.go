package recovery

import (
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

// CanReview permits a review only after the server instance has been observed.
func (r Record) CanReview(instance ServerInstance) bool { return instance != "" }

// BelongsTo reports whether the record comes from the selected launch.
func (r Record) BelongsTo(launch staffing.LaunchRef) bool { return r.Generation == launch }

// ObservationFailed spends a try only if the offered request can still be
// claimed. The return value says whether the record changed.
func (r *Record) ObservationFailed(req Request, now time.Time) bool {
	if !r.Begin(req, now) {
		return false
	}
	r.Retry(req.Member(), now)
	return true
}

// ReviewConversation says whether storage can be queried for this attempt.
func (r *Record) ReviewConversation(req Request, selected staffing.ConversationRef, canResume bool) bool {
	if canResume && selected != "" {
		return true
	}
	r.PrepareConversation(req, canResume, staffing.CheckConversation(selected, staffing.ConversationMissing), nil)
	return false
}

// PlacementCompletion tells the watcher what to publish after a placement.
type PlacementCompletion struct {
	Save, Announce bool
	Err            error
}

// CompletePlacement waits for the new invocation if Staffing accepted it,
// even when closing the old pane failed.
func (r *Record) CompletePlacement(req Request, result staffing.ReplacementResult, cause error, now time.Time) PlacementCompletion {
	if r.AcceptReplacement(req, result) {
		return PlacementCompletion{Save: true, Announce: cause == nil, Err: cause}
	}
	if cause == nil {
		return PlacementCompletion{Announce: true}
	}
	if r.ReplacementFailed(req, cause, now) == ReplacementCanceled {
		cause = nil
	}
	return PlacementCompletion{Save: true, Err: cause}
}
