package ops

import (
	harness "github.com/aq2bq/hergy/internal/agentcli"
)

// RunInternal handles an executable entry used by a terminal launcher.
func RunInternal(argv []string) (bool, int, error) { return harness.RunInternal(executable(), argv) }

// IntegratedAgentKinds lists the kinds in driver registration order.
func IntegratedAgentKinds() []string { return harness.IntegratedKinds() }
