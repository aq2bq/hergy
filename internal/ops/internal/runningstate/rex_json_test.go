package runningstate

import (
	"encoding/json"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
)

func TestRexAttemptKindJSONRoundTrip(t *testing.T) {
	for _, kind := range []string{"claude", "codex", "agy", "opencode", "custom-agent", ""} {
		t.Run(kind, func(t *testing.T) {
			fixture := `{"id":"attempt","label":"demo-lead","kind":"` + kind +
				`","block_id":"block","window_id":"window","seen_block_id":"seen","session_id":"saved"}`
			want := RexAttempt{ID: "attempt", Label: "demo-lead", Kind: agentkind.FromRecord(kind),
				BlockID: "block", WindowID: "window", SeenBlockID: "seen", SessionID: "saved"}
			var got RexAttempt
			if err := json.Unmarshal([]byte(fixture), &got); err != nil || got != want {
				t.Fatalf("unmarshal = %+v, %v, want %+v", got, err, want)
			}
			data, err := json.Marshal(got)
			if err != nil || string(data) != fixture {
				t.Fatalf("marshal = %s, %v, want %s", data, err, fixture)
			}
		})
	}
}
