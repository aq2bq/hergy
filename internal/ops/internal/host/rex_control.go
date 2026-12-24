package host

import (
	"context"

	"github.com/aq2bq/hergy/internal/rexclient"
)

const rexRequestTimeout = rexclient.RequestTimeout

// RexTurnEndpoint selects the endpoint used by the local Rex CLI.
func RexTurnEndpoint(ctx context.Context) (string, error) { return rexclient.Endpoint(ctx) }
