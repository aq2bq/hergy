package display

import (
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestStartConversationReasonText(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	want := map[staffing.StartConversationReason]struct{ key, text string }{
		staffing.NoStartConversationReason:     {"", "[[up.resume.]]"},
		staffing.FreshRequested:                {"", "--fresh"},
		staffing.ResumeUnsupported:             {"up.resume.kind_unsupported", "agent kind does not support resume"},
		staffing.NoPreviousConversation:        {"up.resume.no_member_record", "no record in the last run"},
		staffing.NoConversationRef:             {"up.resume.no_session_reference", "no recorded session reference"},
		staffing.ConversationKindChanged:       {"up.resume.kind_changed", "agent kind changed"},
		staffing.ConversationNotStored:         {"up.resume.not_in_storage", "conversation not in storage"},
		staffing.ConversationReadFailedAtStart: {"up.resume.storage_unavailable", "could not check storage"},
	}
	for reason := range staffing.StartConversationReasonCount {
		tc, ok := want[reason]
		if !ok {
			t.Errorf("no text expectation for conversation reason %d", reason)
			continue
		}
		if tc.key != "" && i18n.T(tc.key) != tc.text {
			t.Errorf("message %q = %q, want %q", tc.key, i18n.T(tc.key), tc.text)
		}
		if got := startConversationReasonText(reason); got != tc.text {
			t.Errorf("conversation reason %d = %q, want %q", reason, got, tc.text)
		}
	}
}

func TestResumeBlockErrorKeepsExistingMessages(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	keys := map[staffing.StartResumeBlock]string{
		staffing.ResumeNotBlocked:    "",
		staffing.ResumeChoiceBlocked: "up.resume.blocked",
		staffing.ResumeNoStart:       "up.resume.none",
	}
	for reason := range staffing.StartResumeBlockCount {
		key, ok := keys[reason]
		if !ok {
			t.Errorf("no key expectation for resume block %d", reason)
			continue
		}
		err := ResumeBlockError(reason)
		if key == "" {
			if err != nil {
				t.Errorf("unblocked resume = %v, want nil", err)
			}
			continue
		}
		want := i18n.T(key)
		if want == "[["+key+"]]" || err == nil || err.Error() != want {
			t.Errorf("resume block %d = %v, want the existing message for %q (%q)", reason, err, key, want)
		}
	}
}

func TestTranscriptConflictKeepsWireCodeAndMessage(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	want := map[staffing.ConversationConflictReason]struct{ code, key string }{
		staffing.NoConversationConflict:       {"", ""},
		staffing.ConversationOverlap:          {"overlap", "transcript.reason.overlap"},
		staffing.ConversationOverlapUnchecked: {"overlap_unchecked", "transcript.reason.overlap_unchecked"},
	}
	for reason := range staffing.ConversationConflictReasonCount {
		tc, ok := want[reason]
		if !ok {
			t.Errorf("no wire and key expectation for conversation conflict %d", reason)
			continue
		}
		if got := ConversationConflictCode(reason); got != tc.code {
			t.Errorf("wire code for conflict %d = %q, want %q", reason, got, tc.code)
		}
		if tc.key != "" {
			message := i18n.T(tc.key)
			if got := TranscriptReasonText(tc.code); message == "[["+tc.key+"]]" || got != message {
				t.Errorf("text for %q = %q, want the existing message for %q (%q)", tc.code, got, tc.key, message)
			}
		}
	}
	if got, want := TranscriptReasonText("format"), i18n.T("transcript.reason.format"); got != want {
		t.Errorf("text for format = %q, want %q", got, want)
	}
}
