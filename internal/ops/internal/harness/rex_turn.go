package harness

import (
	"encoding/json"
	"path/filepath"
	"slices"

	"github.com/aq2bq/hergy/internal/definition"
)

// rexTurnEnv keeps the turn callback associated with its invocation when
// Rex restores the program's argv into a new environment.
func rexTurnEnv(stateDir, generation, attempt string) []string {
	return []string{"/usr/bin/env", EnvRexGeneration + "=" + generation, EnvRexAttempt + "=" + attempt,
		"XDG_STATE_HOME=" + filepath.Dir(stateDir)}
}

// RexClaudeArgs embeds the run identity in hergy's generated Stop command.
func RexClaudeArgs(start *definition.Start, stateDir, generation, attempt string) []string {
	if !start.Signal.Wired || len(start.Signal.Args) != 2 {
		return start.StartArgs()
	}
	var settings claudeSettings
	if err := json.Unmarshal([]byte(start.Signal.Args[1]), &settings); err != nil {
		return start.StartArgs()
	}
	stop := settings.Hooks["Stop"]
	if len(stop) != 1 || len(stop[0].Hooks) != 1 {
		return start.StartArgs()
	}
	hook := &stop[0].Hooks[0]
	hook.Command = shellWords(rexTurnEnv(stateDir, generation, attempt)...) + " " + hook.Command
	member := *start
	member.Signal.Args = slices.Clone(start.Signal.Args)
	member.Signal.Args[1] = jsonText(settings)
	return member.StartArgs()
}

// ForgetRexAttempt removes files owned by a stopped member invocation.
func ForgetRexAttempt(stateDir, kind, attempt string) error {
	switch kind {
	case "codex":
		return ForgetRexCredential(stateDir, attempt)
	case "opencode":
		return ForgetRexOpenCode(stateDir, attempt)
	default:
		return nil
	}
}
