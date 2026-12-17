package harness

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/ops/internal/transcript"
)

// CheckNativeSessions finds the requested conversations in the member's own
// storage. An error leaves any conversations already found usable.
func CheckNativeSessions(ctx context.Context, start definition.Start, ids []string) (map[string]bool, error) {
	return checkNativeSessions(ctx, start, ids, openCodeList)
}

type sessionList func(context.Context, definition.Start, []string) ([]byte, error)

func checkNativeSessions(ctx context.Context, start definition.Start, ids []string, list sessionList) (map[string]bool, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	switch start.Kind {
	case "opencode":
		raw, err := list(ctx, start, []string{"session", "list", "--format", "json", "--max-count", "2147483647"})
		if err != nil {
			return nil, err
		}
		var rows []struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &rows); err != nil {
			return nil, err
		}
		if rows == nil {
			return nil, fs.ErrInvalid
		}
		found := make(map[string]bool, len(rows))
		for _, row := range rows {
			if row.ID == "" {
				return nil, fs.ErrInvalid
			}
			found[row.ID] = true
		}
		return found, nil
	case "codex":
		dir, err := memberStorage(start, "CODEX_HOME", ".codex", "sessions")
		if err != nil {
			return nil, err
		}
		return searchNativeFiles(ctx, dir, ids, true)
	case "claude":
		dir, err := memberStorage(start, "CLAUDE_CONFIG_DIR", ".claude", "projects")
		if err != nil {
			return nil, err
		}
		return searchNativeFiles(ctx, dir, ids, false)
	default:
		return nil, fs.ErrInvalid
	}
}

func memberStorage(start definition.Start, variable, fallback, subdir string) (string, error) {
	value := effectiveValue(start, variable)
	if value == "" {
		home := effectiveValue(start, "HOME")
		if home == "" {
			var err error
			home, err = os.UserHomeDir()
			if err != nil {
				return "", err
			}
		}
		value = filepath.Join(home, fallback)
	}
	if !filepath.IsAbs(value) {
		value = filepath.Join(start.Cwd, value)
	}
	return filepath.Join(value, subdir), nil
}

func effectiveValue(start definition.Start, variable string) string {
	if value, ok := start.Env[variable]; ok {
		return value
	}
	return os.Getenv(variable)
}

func searchNativeFiles(ctx context.Context, dir string, ids []string, codex bool) (map[string]bool, error) {
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	found := make(map[string]bool)
	err = fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		depth := strings.Count(path, "/")
		if !codex && entry.IsDir() && depth >= 1 {
			return fs.SkipDir
		}
		if !entry.Type().IsRegular() || (!codex && depth != 1) {
			return nil
		}
		for _, id := range ids {
			if nativeFileMatches(entry.Name(), id, codex) {
				found[id] = true
			}
		}
		return nil
	})
	return found, err
}

func nativeFileMatches(filename, id string, codex bool) bool {
	if codex {
		return transcript.CodexRolloutMatches(filename, id)
	}
	return filename == id+".jsonl"
}

func openCodeList(ctx context.Context, start definition.Start, args []string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "opencode", args...) //nolint:gosec // Only the fixed session list command and flags are passed.
	cmd.Dir = start.Cwd
	cmd.Env = cmd.Environ()
	for name, value := range start.Env {
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	return cmd.Output()
}
