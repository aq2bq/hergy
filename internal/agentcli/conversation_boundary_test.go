package agentcli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestHookConversationSeparatesUncheckedMissingAndReadFailure(t *testing.T) {
	const id = "12345678-90ab-cdef-1234-567890abcdef"
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	check := func(source, session string, checked, found bool, wantErr error) {
		t.Helper()
		got := (Notice{Source: source, SessionID: session}).ObserveConversation(t.Context())
		if got.SessionID != session || got.Checked != checked || got.Found != found || !errors.Is(got.Err, wantErr) {
			t.Fatalf("%s conversation %q = %+v, want the same ID with checked=%t found=%t error=%v",
				source, session, got, checked, found, wantErr)
		}
	}

	check("claude", id, false, false, nil)
	check("codex", "", false, false, nil)
	check("codex", id, true, false, fs.ErrNotExist)

	sessions := filepath.Join(home, "sessions")
	if err := os.Mkdir(sessions, 0o700); err != nil {
		t.Fatal(err)
	}
	check("codex", id, true, false, nil)
	if err := os.WriteFile(filepath.Join(sessions, "rollout-fixture-"+id+".jsonl.zst"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	check("codex", id, true, true, nil)
}
