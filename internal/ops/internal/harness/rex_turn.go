package harness

import (
	"path/filepath"
)

// rexTurnEnv keeps the turn callback associated with its invocation when
// Rex restores the program's argv into a new environment.
func rexTurnEnv(stateDir, generation, attempt string) []string {
	return []string{"/usr/bin/env", EnvRexGeneration + "=" + generation, EnvRexAttempt + "=" + attempt,
		"XDG_STATE_HOME=" + filepath.Dir(stateDir)}
}
