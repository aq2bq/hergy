package harness

import (
	"context"
	"encoding/json"
	"io/fs"
	"os/exec"
	"regexp"

	"github.com/aq2bq/hergy/internal/definition"
)

var openCode = Driver{ready: openCodeReady, resume: nativeResume{"--session", findOpenCodeSessions}}

// OpenCode draws this row once the composer can submit the bootstrap. A narrow
// terminal may display only the model.
var openCodeModelRow = regexp.MustCompile(`(?m)^[ 	]*┃[ 	]+\S[^\n]*\n[ 	]*╹▀`)

func openCodeReady(state string, capture func() (string, error)) (string, error) {
	if state == "idle" || state == "done" {
		screen, err := capture()
		if err != nil || !openCodeModelRow.MatchString(screen) {
			return "", err
		}
	}
	return state, nil
}

type sessionList func(context.Context, definition.Start, []string) ([]byte, error)

func findOpenCodeSessions(ctx context.Context, start definition.Start, _ []string) (map[string]bool, error) {
	return readOpenCodeSessionList(ctx, start, openCodeList)
}

func readOpenCodeSessionList(ctx context.Context, start definition.Start, list sessionList) (map[string]bool, error) {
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
