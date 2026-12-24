package agentcli

import (
	"errors"
	"testing"

	"github.com/aq2bq/hergy/internal/rexclient"
)

func TestDriverReadyPreservesStartupCapturePolicy(t *testing.T) {
	captureErr := errors.New("screen unavailable")
	for _, tc := range []struct {
		name, driver   string
		report, want   rexclient.Status
		screen         string
		captureErr     error
		wantCapture    bool
		wantCaptureErr bool
	}{
		{name: "default leaves unknown alone", driver: "custom", report: rexclient.StatusUnknown, want: rexclient.StatusUnknown},
		{name: "Claude trusts even an unknown report", driver: "claude", report: rexclient.StatusUnknown, want: rexclient.StatusUnknown},
		{name: "Claude trusts an error report", driver: "claude", report: rexclient.StatusError, want: rexclient.StatusError},
		{name: "Claude detects a question only without a report", driver: "claude", screen: "Allow external CLAUDE.md file imports?", want: rexclient.StatusBlocked, wantCapture: true},
		{name: "Claude still waits on a quiet screen", driver: "claude", screen: "Loading...", wantCapture: true},
		{name: "Agy waits while signing in", driver: "agy", report: rexclient.StatusBlocked, screen: "Signing in...", wantCapture: true},
		{name: "Agy keeps blocked on a capture failure", driver: "agy", report: rexclient.StatusBlocked, want: rexclient.StatusBlocked, captureErr: captureErr, wantCapture: true},
		{name: "Agy trusts other reports", driver: "agy", report: rexclient.StatusIdle, want: rexclient.StatusIdle},
		{name: "OpenCode waits for a model even after done", driver: "opencode", report: rexclient.StatusDone, wantCapture: true},
		{name: "OpenCode keeps done with a model", driver: "opencode", report: rexclient.StatusDone, want: rexclient.StatusDone, screen: "   ┃  Build · Model\n   ╹▀▀▀", wantCapture: true},
		{name: "OpenCode returns a capture failure", driver: "opencode", report: rexclient.StatusIdle, captureErr: captureErr, wantCapture: true, wantCaptureErr: true},
		{name: "OpenCode trusts a blocked report", driver: "opencode", report: rexclient.StatusBlocked, want: rexclient.StatusBlocked},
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
