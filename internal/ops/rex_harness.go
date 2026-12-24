package ops

import (
	"errors"

	"github.com/aq2bq/hergy/internal/ops/internal/harness"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/screenlog"
)

// RunInternal handles an executable entry used by a terminal launcher.
func RunInternal(argv []string) (bool, int, error) { return harness.RunInternal(executable(), argv) }

func forgetStoppedRex(state runningstate.State, member string) error {
	dir, err := screenlog.DefaultDir()
	if err != nil {
		return err
	}
	for _, attempt := range state.RexAttempts() {
		if member == "" || attempt.Label == member {
			err = errors.Join(err, harness.Lookup(attempt.Kind).Forget(dir, attempt.ID))
		}
	}
	return err
}

// IntegratedAgentKinds lists the kinds for which hergy has a driver.
func IntegratedAgentKinds() []string { return harness.IntegratedKinds() }
