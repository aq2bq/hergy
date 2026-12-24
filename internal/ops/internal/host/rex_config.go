package host

import (
	"context"

	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
)

// CheckRexConfig reads the rule check until the Recovery caller uses rexrules directly.
func CheckRexConfig(ctx context.Context, path string) (rexrules.Config, error) {
	return rexrules.CheckConfig(ctx, path)
}
