package rexclient

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"syscall"
)

// ErrConfigCheck is a check failure with Rex's private diagnostic text removed.
var ErrConfigCheck = errors.New("rex config check unavailable")

// CheckResumeConfig returns the structured result only. Rex stderr may quote
// commands or settings and must not escape into a hergy error.
func CheckResumeConfig(ctx context.Context, path string) ([]byte, error) {
	args := []string{"config", "check", "--json"}
	if path != "" {
		args = append(args, path)
	}
	raw, _ := run(ctx, nil, args...)
	if !json.Valid(raw) {
		return nil, ErrConfigCheck
	}
	return raw, nil
}

var errRexReload = errors.New("Rex configuration reload unavailable") //nolint:staticcheck // ST1005: preserve Rex as a proper name in the diagnostic.

// RexConfigGeneration reads the local server's generation, or zero when Rex is stopped.
func RexConfigGeneration(ctx context.Context) (uint64, error) {
	endpoint, err := Endpoint(ctx)
	if err != nil {
		message := strings.ToLower(err.Error())
		if strings.Contains(message, "connect") || strings.Contains(message, "not running") || strings.Contains(message, "no rex server") {
			return 0, nil
		}
		return 0, errRexReload
	}
	control, err := OpenControl(ctx, endpoint)
	if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) {
		return 0, nil
	}
	if err != nil {
		return 0, errRexReload
	}
	defer control.Close()
	var status struct {
		Config struct{ Generation uint64 }
	}
	if _, err := control.Call(ctx, "server.status", struct{}{}, &status, ignoreRexConfigEvent); err != nil || status.Config.Generation == 0 {
		return 0, errRexReload
	}
	return status.Config.Generation, nil
}

// ReloadRexConfig invokes the same local control method as rex config reload.
func ReloadRexConfig(ctx context.Context) error {
	endpoint, err := Endpoint(ctx)
	if err != nil {
		return errRexReload
	}
	control, err := OpenControl(ctx, endpoint)
	if err != nil {
		return errRexReload
	}
	defer control.Close()
	var reload struct{ Generation uint64 }
	if _, err := control.Call(ctx, "server.config_reload", struct{}{}, &reload, ignoreRexConfigEvent); err != nil || reload.Generation == 0 {
		return errRexReload
	}
	return nil
}

func ignoreRexConfigEvent(Event) {}
