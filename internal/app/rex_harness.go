package app

import (
	harness "github.com/aq2bq/hergy/internal/agentcli"
)

// RunInternal handles an executable entry used by a terminal launcher.
func RunInternal(argv []string) (bool, int, error) { return harness.RunInternal(executable(), argv) }
