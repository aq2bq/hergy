package host

import (
	"context"

	"github.com/aq2bq/hergy/internal/ops/internal/rexrules"
	"github.com/aq2bq/hergy/internal/rexclient"
)

// CheckRexConfig reads the structured rule check for the default or staged configuration.
func CheckRexConfig(ctx context.Context, path string) (rexrules.Config, error) {
	raw, err := rexclient.CheckResumeConfig(ctx, path)
	if err != nil {
		return rexrules.Config{}, err
	}
	config, err := rexrules.ReadConfig(raw)
	if err != nil {
		return rexrules.Config{}, rexclient.ErrConfigCheck
	}
	return config, nil
}

// RexConfigGeneration reads the server configuration generation.
func RexConfigGeneration(ctx context.Context) (uint64, error) {
	return rexclient.RexConfigGeneration(ctx)
}

// ReloadRexConfig reloads the local Rex configuration.
func ReloadRexConfig(ctx context.Context) error { return rexclient.ReloadRexConfig(ctx) }
