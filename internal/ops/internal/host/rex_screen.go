package host

import (
	"context"
	"strings"

	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
)

type ScreenTarget struct {
	connection *rexControl
	key        rexBlockKey
	version    uint64
	run        runningstate.State
	attempt    runningstate.RexAttempt
}

func (r *RexReader) Screen(ctx context.Context, target ScreenTarget) (string, error) {
	return rexRead(ctx, r, func(ctx context.Context, f *rexFeed) (string, error) {
		if !f.matchesScreen(target) {
			return "", errRexLayout
		}
		text, err := f.screen(ctx, target)
		if err != nil {
			return "", err
		}
		state, found, err := r.store.Read(target.run.Name())
		if err != nil {
			return "", err
		}
		if !found || state.Generation() != target.run.Generation() {
			return "", runningstate.ErrRunChanged
		}
		for _, a := range state.RexAttempts() {
			if a.ID == target.attempt.ID && a.WindowID == target.attempt.WindowID && a.BlockID == target.key.block && a.Label == target.attempt.Label {
				return text, nil
			}
		}
		return "", errRexLayout
	})
}

func (f *rexFeed) matchesScreen(target ScreenTarget) bool {
	if target.connection != f.control || f.drain() != nil {
		return false
	}
	block := f.blocks[target.key]
	return block != nil && block.version == target.version && block.dirty == 0
}

func (f *rexFeed) screen(ctx context.Context, target ScreenTarget) (string, error) {
	const maxBytes = 960 * 1024
	var first struct {
		Content string
		ID      *uint64
	}
	err := f.blockCall(ctx, target.key, "format", map[string]any{"format": "text", "trim": true, "unwrap": true, "max_bytes": maxBytes}, &first)
	if err != nil {
		return "", err
	}
	if !f.matchesScreen(target) {
		return "", errRexLayout
	}
	if first.ID == nil {
		return first.Content, nil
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
		err := f.blockCall(ctx, target.key, "blob_read", map[string]any{"id": id, "offset": text.Len(), "max_bytes": maxBytes}, &chunk)
		if err != nil {
			return "", err
		}
		if !f.matchesScreen(target) || chunk.ID != id || (chunk.Data == "" && !chunk.EOF) {
			return "", errRexLayout
		}
		text.WriteString(chunk.Data)
		if chunk.EOF {
			return text.String(), nil
		}
	}
}
