package harness

import (
	"context"
	"path/filepath"

	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/ops/internal/transcript"
)

// Resume binds the native storage check to the arguments that open a session.
type Resume interface {
	Find(context.Context, definition.Start, []string) (map[string]bool, error)
	Args(string) []string
}

type nativeResume struct {
	option string
	find   func(context.Context, definition.Start, []string) (map[string]bool, error)
}

func (r nativeResume) Find(ctx context.Context, start definition.Start, ids []string) (map[string]bool, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	return r.find(ctx, start, ids)
}

func (r nativeResume) Args(id string) []string { return []string{r.option, id} }

// Resume reports whether the driver can find and resume native sessions.
func (d Driver) Resume() (Resume, bool) { return d.resume, d.resume != nil }

// ReportedSession extracts only a native session reference from a Rex resume command.
func (d Driver) ReportedSession(command []string) string {
	if d.kind == "opencode" && len(command) == 5 &&
		filepath.Base(command[0]) == "hergy" && command[1] == RexOpenCodeLauncher && openCodeID.MatchString(command[4]) {
		return command[4]
	}
	r, ok := d.resume.(nativeResume)
	if !ok || len(command) < 3 || filepath.Base(command[0]) != d.kind || command[1] != r.option {
		return ""
	}
	if (d.kind == "opencode" && openCodeID.MatchString(command[2])) || transcript.IsUUID(command[2]) {
		return command[2]
	}
	return ""
}
