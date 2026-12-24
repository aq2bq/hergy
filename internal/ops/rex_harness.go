package ops

import (
	"errors"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/screenlog"
	"github.com/aq2bq/hergy/internal/staffing"
)

// RunInternal handles an executable entry used by a terminal launcher.
func RunInternal(argv []string) (bool, int, error) { return harness.RunInternal(executable(), argv) }

func forgetDownRex(launch *staffing.Launch, member string) error {
	dir, err := screenlog.DefaultDir()
	if err != nil {
		return err
	}
	for _, attempt := range launch.Invocations() {
		if member == "" || attempt.Label == member {
			err = errors.Join(err, harness.Lookup(attempt.Kind).Forget(dir, string(attempt.ID)))
		}
	}
	return err
}

// IntegratedAgentKinds lists the kinds in driver registration order.
func IntegratedAgentKinds() []string { return harness.IntegratedKinds() }
