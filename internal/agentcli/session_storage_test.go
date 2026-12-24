package agentcli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
)

func TestNativeResumeStorage(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	write := func(path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(home, "sessions", "2026", "rollout-2026-live.jsonl"))
	write(filepath.Join(home, "archived_sessions", "rollout-2026-archived.jsonl"))
	write(filepath.Join(home, "projects", "repo", "live.jsonl"))
	write(filepath.Join(home, "projects", "repo", "subagents", "archived.jsonl"))
	for _, start := range []staffing.MemberStart{
		{Kind: agentkind.FromProfile("codex"), Env: map[string]string{"CODEX_HOME": home}},
		{Kind: agentkind.FromProfile("claude"), Env: map[string]string{"CLAUDE_CONFIG_DIR": home}},
	} {
		resume, ok := Lookup(start.Kind).Resume()
		if !ok {
			t.Fatalf("%s has no resume driver", start.Kind)
		}
		got, err := resume.Find(t.Context(), start, []string{"live", "archived"})
		if err != nil || !got["live"] || got["archived"] {
			t.Fatalf("%s storage = %v, %v", start.Kind, got, err)
		}
	}
}

func TestOpenCodeResumeChecksListAndPropagatesFailure(t *testing.T) {
	start := staffing.MemberStart{Kind: agentkind.FromProfile("opencode"), Cwd: t.TempDir(), Env: map[string]string{"OPENCODE_DB": "/test/db"}}
	got, err := readOpenCodeSessionList(t.Context(), start, func(_ context.Context, s staffing.MemberStart, args []string) ([]byte, error) {
		if !slices.Equal(args[:3], []string{"session", "list", "--format"}) || s.Cwd != start.Cwd || s.Env["OPENCODE_DB"] != "/test/db" {
			t.Fatalf("incorrect listing: %v, %s", args, s.Cwd)
		}
		return []byte(`[{"id":"ses_current"}]`), nil
	})
	if err != nil || !got["ses_current"] || got["ses_other"] {
		t.Fatalf("opencode storage = %v, %v", got, err)
	}
	want := errors.New("unreadable")
	_, err = readOpenCodeSessionList(t.Context(), start, func(context.Context, staffing.MemberStart, []string) ([]byte, error) {
		return nil, want
	})
	if !errors.Is(err, want) {
		t.Fatalf("unreadable listing returned %v", err)
	}
}
