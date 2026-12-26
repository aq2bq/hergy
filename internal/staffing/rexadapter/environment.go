package rexadapter

import "os"

// PlacementEnv carries the launch environment and keeps its Rex server fixed.
func PlacementEnv(values map[string]string) map[string]string {
	env := make(map[string]string)
	for _, key := range []string{"PATH", "LANG", "REX_SERVER", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "HERGY_RELEASE", "HERGY_BIN"} {
		if val, ok := os.LookupEnv(key); ok && (key != "REX_SERVER" || val != "") {
			env[key] = val
		}
	}
	// Members and the watcher use the launcher's server to find their team instance.
	for key, val := range values {
		if key != "REX_SERVER" {
			env[key] = val
		}
	}
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME"} {
		if env[key] == "" {
			delete(env, key)
		}
	}
	return env
}
