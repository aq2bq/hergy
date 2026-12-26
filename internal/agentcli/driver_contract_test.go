package agentcli

import "testing"

func TestDriverLaunchAndHookContract(t *testing.T) {
	for _, entry := range drivers {
		t.Run(entry.name, func(t *testing.T) {
			for _, tc := range []struct {
				callback, optOut    string
				implemented, absent bool
			}{
				{"plan", "directLaunch", entry.plan != nil, entry.directLaunch},
				{"forget", "noForget", entry.forget != nil, entry.noForget},
				{"hook.wire", "noHook", entry.hook.wire != nil, entry.noHook},
			} {
				switch {
				case !tc.implemented && !tc.absent:
					t.Errorf("driver must implement %s or set %s", tc.callback, tc.optOut)
				case tc.implemented && tc.absent:
					t.Errorf("driver implements %s and also sets %s", tc.callback, tc.optOut)
				}
			}
		})
	}
}
