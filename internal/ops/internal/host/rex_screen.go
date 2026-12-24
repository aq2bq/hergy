package host

import (
	"context"

	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/rexclient"
)

// ScreenTarget binds a requested screen to the connection and block observation.
type ScreenTarget struct {
	connection *rexclient.Control
	key        rexBlockKey
	version    uint64
	run        staffingfile.Reading
	attempt    staffingfile.RexAttempt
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
		return staffingfile.ErrRunChanged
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
	return rexclient.Format(func(method string, args, out any) error {
		return f.blockCall(ctx, target.key, method, args, out)
	}, func() bool { return f.matchesScreen(target) })
}

// formatRexAs preserves the Recovery call site until it moves to its adapter.
func formatRexAs(call func(string, any, any) error, current func() bool, format string) (string, error) {
	return rexclient.FormatAs(call, current, format)
}
