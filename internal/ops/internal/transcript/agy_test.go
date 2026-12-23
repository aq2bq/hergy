package transcript

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestAgyRecordsUseOnlyPublicConversationRows(t *testing.T) {
	brain := t.TempDir()
	put(t, filepath.Join(brain, fixtureID, ".system_generated", "logs", "transcript_full.jsonl"), `
{"step_index":1,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-01-01T00:00:00Z","content":"resumed"}
{"step_index":2,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-01-01T00:00:01Z","content":"<USER_REQUEST>\nquestion\n</USER_REQUEST>\n<USER_SETTINGS_CHANGE>model</USER_SETTINGS_CHANGE>\n<ADDITIONAL_METADATA>metadata</ADDITIONAL_METADATA>"}
{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-01-01T00:00:01Z","thinking":"hidden","tool_calls":[{"name":"read","args":{"path":"fixture.txt"}}]}
{"step_index":4,"source":"MODEL","type":"GENERIC","status":"RUNNING","created_at":"2026-01-01T00:00:02Z","content":"still running"}
{"step_index":5,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-01-01T00:00:03Z","exit_code":0,"content":"contents"}
{"step_index":6,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-01-01T00:00:03Z","content":"answer"}
{"step_index":7,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"unplaced"}
corrupt
`)
	got, err := ReadAgy(t.Context(), brain, fixtureID)
	assertRecords(t, got, err, []Kind{Received, ToolCall, ToolResult, Sent},
		[]string{"question", `read {"path":"fixture.txt"}`, "contents", "answer"}, 1, 1)
	if !got.Events[0].At.Equal(got.Events[1].At) || !got.Events[2].At.Equal(got.Events[3].At) {
		t.Fatalf("lost same-second event times: %+v", got.Events)
	}
	if _, err := ReadAgy(t.Context(), brain, "../outside"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("non-conversation path = %v", err)
	}
}
