package staffing

import (
	"maps"

	"github.com/aq2bq/hergy/internal/settings"
)

// PaneEnv is the environment a pane is made with: the profile's own env, with
// hergy's GY_ACTOR set to the agent name the pane answers to ("<team>-<member>"
// or "<team>-<worker>"). A profile that writes GY_ACTOR does not win; validate
// warns about it, because the pane never sees that value (r-1c42).
func PaneEnv(env map[string]string, agentName string) map[string]string {
	out := make(map[string]string, len(env)+1)
	maps.Copy(out, env)
	out[settings.ActorEnv] = agentName
	return out
}
