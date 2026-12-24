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
				if value, set := env[key]; value != tc.value || set == tc.absent {
					t.Errorf("%s = %q, present=%t for %s", key, value, set, tc.name)
				}
			}
		})
	}
}
