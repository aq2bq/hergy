package host

import (
	"context"
	"strings"

	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
)

// ScreenTarget binds a requested screen to the connection and block observation.
type ScreenTarget struct {
	connection *rexControl
	key        rexBlockKey
	version    uint64
	run        runningstate.State
	attempt    runningstate.RexAttempt
}

// Screen returns a complete terminal body for the current target.
func (r *RexReader) Screen(ctx context.Context, target ScreenTarget) (string, error) {
	return rexRead(ctx, r, func(ctx context.Context, f *rexFeed) (string, error) {
		if !f.matchesScreen(target) {
			return "", errRexLayout
		}
		text, err := f.screen(ctx, target)
		if err != nil {
			return "", err
		}
		if err := r.checkScreenRun(target); err != nil {
			return "", err
		}
		if !f.matchesScreen(target) {
			return "", errRexLayout
		}
		return text, nil
	})
}

func (r *RexReader) checkScreenRun(target ScreenTarget) error {
	if r.store.SameFile(target.run) {
		return nil
	}
	state, found, err := r.store.Read(target.run.Name())
	if err != nil {
		return err
	}
	if !found || state.Generation() != target.run.Generation() {
		return runningstate.ErrRunChanged
	}
	for _, a := range state.RexAttempts() {
		if a.ID == target.attempt.ID && a.WindowID == target.attempt.WindowID && a.BlockID == target.key.block && a.Label == target.attempt.Label {
			return nil
		}
	}
	return errRexLayout
}

func (f *rexFeed) matchesScreen(target ScreenTarget) bool {
	if target.connection != f.control || f.drain() != nil {
		return false
	}
	block := f.blocks[target.key]
	return block != nil && block.version == target.version && block.dirty == 0
}

func (f *rexFeed) screen(ctx context.Context, target ScreenTarget) (string, error) {
	return formatRex(func(method string, args, out any) error {
		return f.blockCall(ctx, target.key, method, args, out)
	}, func() bool { return f.matchesScreen(target) })
}

func formatRex(call func(string, any, any) error, current func() bool) (string, error) {
	return formatRexAs(call, current, "text")
}

func formatRexAs(call func(string, any, any) error, current func() bool, format string) (string, error) {
	const maxBytes = 960 * 1024
	var first struct {
		Content string
		ID      *uint64
	}
	err := call("format", map[string]any{"format": format, "trim": true, "unwrap": format == "text", "max_bytes": maxBytes}, &first)
	if err != nil {
		return "", err
	}
	if !current() {
		return "", errRexLayout
	}
	if first.ID == nil {
		return captureLineEnding(first.Content), nil
	}
	var text strings.Builder
	text.WriteString(first.Content)
	id := *first.ID
	for {
		var chunk struct {
			Data string
			ID   uint64
			EOF  bool
		}
		err := call("blob_read", map[string]any{"id": id, "offset": text.Len(), "max_bytes": maxBytes}, &chunk)
		if err != nil {
			return "", err
		}
		if !current() || chunk.ID != id || (chunk.Data == "" && !chunk.EOF) {
			return "", errRexLayout
		}
		text.WriteString(chunk.Data)
		if chunk.EOF {
			return captureLineEnding(text.String()), nil
		}
	}
}

// The legacy rex capture command ensures a final newline in its stdout.
func captureLineEnding(text string) string {
	if strings.HasSuffix(text, "\n") {
		return text
	}
	return text + "\n"
}
