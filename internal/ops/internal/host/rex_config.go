package host

import (
	"context"
	"errors"
	"strings"
	"syscall"

	"github.com/aq2bq/hergy/internal/ops/internal/host/internal/rexcmd"
	"github.com/aq2bq/hergy/internal/ops/internal/rexrules"
)

// CheckRexConfig reads the structured rule check for the default or staged configuration.
func CheckRexConfig(ctx context.Context, path string) (rexrules.Config, error) {
	raw, err := rexcmd.CheckResumeConfig(ctx, path)
	if err != nil {
		return rexrules.Config{}, err
	}
	config, err := rexrules.ReadConfig(raw)
	if err != nil {
		return rexrules.Config{}, rexcmd.ErrConfigCheck
	}
	return config, nil
}

var errRexReload = errors.New("Rex configuration reload unavailable")

// RexConfigGeneration reads the local server's generation, or zero when Rex is stopped.
func RexConfigGeneration(ctx context.Context) (uint64, error) {
	endpoint, err := RexTurnEndpoint(ctx)
	if err != nil {
		message := strings.ToLower(err.Error())
		if strings.Contains(message, "connect") || strings.Contains(message, "not running") || strings.Contains(message, "no rex server") {
			return 0, nil
		}
		return 0, errRexReload
	}
	control, err := openRexControl(ctx, endpoint)
	if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) {
		return 0, nil
	}
	if err != nil {
		return 0, errRexReload
	}
	defer control.close()
	var status struct {
		Config struct{ Generation uint64 }
	}
	if _, err := control.call(ctx, "server.status", struct{}{}, &status, ignoreRexConfigEvent); err != nil || status.Config.Generation == 0 {
		return 0, errRexReload
	}
	return status.Config.Generation, nil
}

// ReloadRexConfig invokes the same local control method as rex config reload.
func ReloadRexConfig(ctx context.Context) error {
	endpoint, err := RexTurnEndpoint(ctx)
	if err != nil {
		return errRexReload
	}
	control, err := openRexControl(ctx, endpoint)
	if err != nil {
		return errRexReload
	}
	defer control.close()
	var reload struct{ Generation uint64 }
	if _, err := control.call(ctx, "server.config_reload", struct{}{}, &reload, ignoreRexConfigEvent); err != nil || reload.Generation == 0 {
		return errRexReload
	}
	return nil
}

func ignoreRexConfigEvent(rexEvent) {}
