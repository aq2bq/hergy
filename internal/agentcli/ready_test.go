package agentcli

import (
	"errors"
	"testing"
)

func TestDriverReadyPreservesStartupCapturePolicy(t *testing.T) {
	captureErr := errors.New("screen unavailable")
	for _, tc := range []struct {
		name, driver   string
		report, want   string
		screen         string
		captureErr     error
		wantCapture    bool
		wantCaptureErr bool
	}{
		{name: "default leaves unknown alone", driver: "custom", report: "future", want: "future"},
		{name: "Claude trusts even an unknown report", driver: "claude", report: "future", want: "future"},
		{name: "Claude trusts an error report", driver: "claude", report: "error", want: "error"},
		{name: "Claude detects a question only without a report", driver: "claude", screen: "Allow external CLAUDE.md file imports?", want: "blocked", wantCapture: true},
		{name: "Claude still waits on a quiet screen", driver: "claude", screen: "Loading...", wantCapture: true},
		{name: "Agy waits while signing in", driver: "agy", report: "blocked", screen: "Signing in...", wantCapture: true},
		{name: "Agy keeps blocked on a capture failure", driver: "agy", report: "blocked", want: "blocked", captureErr: captureErr, wantCapture: true},
		{name: "Agy trusts other reports", driver: "agy", report: "idle", want: "idle"},
		{name: "OpenCode waits for a model even after done", driver: "opencode", report: "done", wantCapture: true},
		{name: "OpenCode keeps done with a model", driver: "opencode", report: "done", want: "done", screen: "   ┃  Build · Model\n   ╹▀▀▀", wantCapture: true},
		{name: "OpenCode returns a capture failure", driver: "opencode", report: "idle", captureErr: captureErr, wantCapture: true, wantCaptureErr: true},
		{name: "OpenCode trusts a blocked report", driver: "opencode", report: "blocked", want: "blocked"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var captured bool
			got, err := driverNamed(tc.driver).Ready(tc.report, func() (string, error) {
				captured = true
				return tc.screen, tc.captureErr
			})
			var wantErr error
			if tc.wantCaptureErr {
				wantErr = tc.captureErr
			}
			if got != tc.want || captured != tc.wantCapture || !errors.Is(err, wantErr) {
				t.Errorf("Ready = %v, %v (captured %v), want %v, %v (captured %v)", got, err, captured, tc.want, wantErr, tc.wantCapture)
			}
		})
	}
}
