package harness

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/ops/internal/recovery"
)

func TestClaudeRecoveryClassifiesCapturedScreens(t *testing.T) {
	for _, tc := range []struct {
		name    string
		hadTurn bool
		want    recovery.Reason
	}{
		{"resting", false, recovery.Resting},
		{"suggestion", true, recovery.Resting},
		{"draft", false, recovery.Draft},
		{"turn", true, recovery.Turn},
		{"background", true, recovery.Background},
		{"turn-60", true, recovery.Turn},
		{"turn-40", true, recovery.Turn},
		{"background-60", true, recovery.Background},
		{"background-40", true, recovery.Unknown},
		{"background-40", false, recovery.Resting},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("testdata", "recovery", tc.name+".vt"))
			if err != nil {
				t.Fatal(err)
			}
			if got := Lookup(agentkind.FromProfile("claude")).LiveRecovery().ScreenState(string(raw), tc.hadTurn); got != tc.want {
				t.Fatalf("state = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestClaudeRecoveryDoesNotTreatAnUnframedPromptAsIdle(t *testing.T) {
	for _, screen := range []string{"❯ typed earlier", "unknown screen", "❯\u00a0\x1b[7m "} {
		if got := Lookup(agentkind.FromProfile("claude")).LiveRecovery().ScreenState(screen, false); got != recovery.Unknown {
			t.Fatalf("state = %s for %q", got, screen)
		}
	}
	if got := Lookup(agentkind.FromProfile("claude")).LiveRecovery().ScreenState("Allow external CLAUDE.md file imports?\nNo\n", false); got != recovery.Question {
		t.Fatalf("question state = %s", got)
	}
}

func TestClaudeRecoveryCountsOnlyMessagesFromTheCurrentProcess(t *testing.T) {
	const session = "12345678-90ab-cdef-1234-567890abcdef"
	state := t.TempDir()
	path := filepath.Join(state, "projects", "project")
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	old := "2026-12-23T10:20:30Z"
	raw := `{"type":"user","sessionId":"` + session + `","timestamp":"` + old + `","message":{"content":"previous turn"}}` + "\n"
	if err := os.WriteFile(filepath.Join(path, session+".jsonl"), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	start := staffing.MemberStart{Env: map[string]string{"CLAUDE_CONFIG_DIR": state}}
	at, _ := time.Parse(time.RFC3339, old)
	if got, err := claudeHistory(start, session, at.Add(time.Second)).HadTurn(t.Context()); got || err != nil {
		t.Fatalf("earlier turn = %t, %v", got, err)
	}
	if got, err := claudeHistory(start, session, at).HadTurn(t.Context()); !got || err != nil {
		t.Fatalf("turn at process start = %t, %v", got, err)
	}
}

func TestClaudeRecoveryReadsChangedHistoryUntilTheFirstTurn(t *testing.T) {
	const session = "12345678-90ab-cdef-1234-567890abcdef"
	const before = "2026-12-23T10:20:30Z"
	const after = "2026-12-23T10:20:32Z"
	started, err := time.Parse(time.RFC3339, "2026-12-23T10:20:31Z")
	if err != nil {
		t.Fatal(err)
	}
	for _, changed := range []string{"mtime", "size"} {
		t.Run(changed, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "projects", "project")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(dir, session+".jsonl")
			write := func(stamp, text string, mtime time.Time) {
				t.Helper()
				raw := `{"type":"last-prompt","sessionId":"` + session + `"}` + "\n" +
					`{"type":"user","sessionId":"` + session + `","timestamp":"` + stamp +
					`","message":{"content":"` + text + `"}}` + "\n"
				if err := os.WriteFile(file, []byte(raw), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(file, mtime, mtime); err != nil {
					t.Fatal(err)
				}
			}
			check := func(history TurnHistory, want bool) {
				t.Helper()
				if got, err := history.HadTurn(t.Context()); got != want || err != nil {
					t.Fatalf("had turn = %v, %v, want %v", got, err, want)
				}
			}
			start := staffing.MemberStart{Env: map[string]string{"CLAUDE_CONFIG_DIR": root}}
			driver := Lookup(agentkind.FromProfile("claude")).LiveRecovery()
			history := driver.History(start, session, started)
			write(before, "message", started)
			check(history, false)
			write(after, "message", started)
			check(history, false)
			if changed == "mtime" {
				write(after, "message", started.Add(time.Second))
			} else {
				write(after, "longer message", started)
			}
			check(history, true)
			check(driver.History(start, session, started.Add(time.Minute)), false)
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			check(history, true)
		})
	}
}
