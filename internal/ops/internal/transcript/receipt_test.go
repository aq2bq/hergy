package transcript

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

func TestReceivedPromptMatchesOnlyClaudePasteEnvelopesAndNewUserRows(t *testing.T) {
	const prompt = "Read the fixture.\nReturn the result."
	const wrapped = "\n\n<pasted_content id=\"8e4b\">\n" + prompt + "\n</pasted_content id=\"8e4b\">\n"
	sentAt := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		kind string
		body string
		at   time.Time
		want bool
	}{
		{"fresh matching paste", "user", wrapped, sentAt.Add(time.Millisecond), true},
		{"fresh plain prompt", "user", prompt, sentAt.Add(time.Millisecond), true},
		{"previous paste", "user", wrapped, sentAt.Add(-time.Millisecond), false},
		{"assistant echo", "assistant", wrapped, sentAt.Add(time.Millisecond), false},
		{"embedded in other input", "user", "Quote this:\n" + wrapped, sentAt.Add(time.Millisecond), false},
		{"wrong closing marker", "user", "<pasted_content id=\"8e4b\">\n" + prompt + "\n</pasted_content id=\"1234\">", sentAt.Add(time.Millisecond), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			record, err := json.Marshal(map[string]any{"type": tc.kind, "sessionId": fixtureID,
				"timestamp": tc.at, "message": map[string]string{"content": tc.body}})
			if err != nil {
				t.Fatal(err)
			}
			put(t, filepath.Join(root, "projects", "fixture", fixtureID+".jsonl"), string(record))
			if got := (Locations{Claude: root}).ReceivedPrompt(t.Context(), "claude", "id", fixtureID, sentAt, prompt); got != tc.want {
				t.Fatalf("received = %v, want %v", got, tc.want)
			}
		})
	}
}
