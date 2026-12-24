package display

import (
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
)

const (
	transcriptOverlapCode          = "overlap"
	transcriptOverlapUncheckedCode = "overlap_unchecked"
)

// ConversationConflictCode projects a Staffing conflict to its transcript wire code.
func ConversationConflictCode(reason staffing.ConversationConflictReason) string {
	switch reason {
	case staffing.ConversationOverlap:
		return transcriptOverlapCode
	case staffing.ConversationOverlapUnchecked:
		return transcriptOverlapUncheckedCode
	default:
		return ""
	}
}

// TranscriptReasonText renders the reason reported for an unreadable conversation.
func TranscriptReasonText(code string) string {
	switch code {
	case transcriptOverlapCode:
		return i18n.T("transcript.reason.overlap")
	case transcriptOverlapUncheckedCode:
		return i18n.T("transcript.reason.overlap_unchecked")
	default:
		return i18n.T("transcript.reason." + code)
	}
}
