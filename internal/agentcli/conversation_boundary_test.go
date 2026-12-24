package agentcli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/aq2bq/hergy/internal/staffing"
)

func TestHookConversationSeparatesUncheckedMissingAndReadFailure(t *testing.T) {
	const id = "12345678-90ab-cdef-1234-567890abcdef"
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	check := func(source, session string, want staffing.ConversationStorage) {
		t.Helper()
		got := (Notice{Source: source, SessionID: session}).CheckConversation(t.Context())
		if string(got.Ref()) != session || got.Storage() != want {
			t.Fatalf("%s conversation %q = %q, %v, want the same ref and %v", source, session, got.Ref(), got.Storage(), want)
		}
	}

	check("claude", id, staffing.ConversationUnknown)
	check("codex", "", staffing.ConversationUnknown)
	check("codex", id, staffing.ConversationReadFailed)

	sessions := filepath.Join(home, "sessions")
	if err := os.Mkdir(sessions, 0o700); err != nil {
		t.Fatal(err)
	}
	check("codex", id, staffing.ConversationMissing)
	if err := os.WriteFile(filepath.Join(sessions, "rollout-fixture-"+id+".jsonl.zst"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	check("codex", id, staffing.ConversationStored)
}
