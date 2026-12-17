package ops

import (
	"errors"

	"github.com/aq2bq/hergy/internal/ops/internal/harness"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/screenlog"
)

// RexCodexLauncher identifies the internal entry point used by the Rex host.
const RexCodexLauncher = harness.RexCodexLauncher

// ExecRexCodex replaces the internal launcher with the Codex member.
func ExecRexCodex(stateDir, attempt string, args []string) error {
	return harness.ExecRexCodex(stateDir, attempt, args)
}

func forgetStoppedRex(state runningstate.State, member string) error {
	if state.Launch().Backend != runningstate.Rex() {
		return nil
	}
	dir, err := screenlog.DefaultDir()
	if err != nil {
		return err
	}
	for _, attempt := range state.RexAttempts() {
		if attempt.Kind == "codex" && (member == "" || attempt.Label == member) {
			err = errors.Join(err, harness.ForgetRexCredential(dir, attempt.ID))
		}
	}
	return err
}
