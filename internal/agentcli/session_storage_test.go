package agentcli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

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
	for _, tc := range []struct {
		kind, variable string
	}{
		{"codex", "CODEX_HOME"},
		{"claude", "CLAUDE_CONFIG_DIR"},
	} {
		start := SessionEnvironment{Env: map[string]string{tc.variable: home}}
		resume, ok := Lookup(agentkind.FromProfile(tc.kind)).Resume()
		if !ok {
			t.Fatalf("%s has no resume driver", tc.kind)
		}
		got, err := resume.Find(t.Context(), start, []string{"live", "archived"})
		if err != nil || !got["live"] || got["archived"] {
			t.Fatalf("%s storage = %v, %v", tc.kind, got, err)
		}
	}
}

func TestOpenCodeResumeUsesTheProfileModeForSessionList(t *testing.T) {
	base := []string{"session", "list", "--format", "json", "--max-count", "2147483647"}
	for _, tc := range []struct {
		name        string
		profileArgs []string
		wantArgs    []string
	}{
		{name: "service", profileArgs: []string{"--model", "model"}, wantArgs: base},
		{name: "standalone", profileArgs: []string{"--model", "model", "--standalone"}, wantArgs: append(slices.Clone(base), "--standalone")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := SessionEnvironment{Cwd: t.TempDir(), Args: tc.profileArgs, Env: map[string]string{"XDG_DATA_HOME": t.TempDir()}}
			got, err := readOpenCodeSessionList(t.Context(), start, func(_ context.Context, s SessionEnvironment, args []string) ([]byte, error) {
				if !slices.Equal(args, tc.wantArgs) {
					t.Errorf("session list args = %q, want %q", args, tc.wantArgs)
				}
				if s.Cwd != start.Cwd || s.Env["XDG_DATA_HOME"] != start.Env["XDG_DATA_HOME"] {
					t.Fatal("session list did not use the profile's project and data directory")
				}
				return []byte(`[{"id":"ses_current"}]`), nil
			})
			if err != nil || !got["ses_current"] || got["ses_other"] {
				t.Fatalf("opencode storage = %v, %v", got, err)
			}
		})
	}
}

func TestOpenCodeResumePropagatesListFailure(t *testing.T) {
	want := errors.New("unreadable")
	_, err := readOpenCodeSessionList(t.Context(), SessionEnvironment{}, func(context.Context, SessionEnvironment, []string) ([]byte, error) {
		return nil, want
	})
	if !errors.Is(err, want) {
		t.Fatalf("unreadable listing returned %v", err)
	}
}
