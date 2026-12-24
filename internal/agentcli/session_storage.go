package agentcli

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/aq2bq/hergy/internal/staffing"
)

func memberStorage(start staffing.MemberStart, variable, fallback, subdir string) (string, error) {
	var value string
	if variable != "" {
		value = effectiveValue(start, variable)
	}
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

func effectiveValue(start staffing.MemberStart, variable string) string {
	if value, ok := start.Env[variable]; ok {
		return value
	}
	return os.Getenv(variable)
}

func searchNativeFiles(ctx context.Context, dir string, ids []string, depthLimit int, matches func(string, string) bool) (map[string]bool, error) {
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
		if depthLimit > 0 && entry.IsDir() && depth >= depthLimit {
			return fs.SkipDir
		}
		if !entry.Type().IsRegular() || (depthLimit > 0 && depth != depthLimit) {
			return nil
		}
		for _, id := range ids {
			if matches(entry.Name(), id) {
				found[id] = true
			}
		}
		return nil
	})
	return found, err
}
