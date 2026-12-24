package rexadapter

import (
	"os"
	"testing"
)

func TestPlacementXDGEnvironment(t *testing.T) {
	for _, tc := range []struct {
		name   string
		absent bool
		value  string
	}{
		{name: "unset", absent: true},
		{name: "empty"},
		{name: "configured", value: "/configured"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			keys := []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME"}
			for _, key := range keys {
				t.Setenv(key, tc.value)
				if tc.absent {
					if err := os.Unsetenv(key); err != nil {
						t.Fatal(err)
					}
				}
			}
			env := PlacementEnv(nil)
			for _, key := range keys {
				if value, set := env[key]; value != tc.value || set != (tc.value != "") {
					t.Errorf("%s = %q, present=%t for %s", key, value, set, tc.name)
				}
			}
		})
	}
}

func TestPlacementOmitsEmptyXDGOverrides(t *testing.T) {
	const key = "XDG_STATE_HOME"
	t.Setenv(key, "/configured")
	env := PlacementEnv(map[string]string{key: "", "CUSTOM": ""})
	if _, ok := env[key]; ok {
		t.Errorf("empty %s override was forwarded: %q", key, env[key])
	}
	if value, ok := env["CUSTOM"]; !ok || value != "" {
		t.Errorf("other empty override = %q, present=%t", value, ok)
	}
}
