package rexrules

import (
	"context"

	"github.com/aq2bq/hergy/internal/rexclient"
)

// CheckConfig reads the structured rule check for the default or staged configuration.
func CheckConfig(ctx context.Context, path string) (Config, error) {
	raw, err := rexclient.CheckResumeConfig(ctx, path)
	if err != nil {
		return Config{}, err
	}
	config, err := ReadConfig(raw)
	if err != nil {
		return Config{}, rexclient.ErrConfigCheck
	}
	return config, nil
}
