package rexdriver

import (
	"context"
	"encoding/json"

	"github.com/aq2bq/hergy/internal/rexclient/rexfixture"
)

func queryFromCommands(run rexCommand) func(context.Context, string, any, any) error {
	return func(ctx context.Context, method string, input, out any) error {
		request := rexfixture.RexRequest{Method: method}
		raw, err := json.Marshal(input)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &request.Payload); err != nil {
			return err
		}
		data, err := run(ctx, nil, request.Args()...)
		if err != nil {
			return err
		}
		return json.Unmarshal([]byte(request.Result(data)), out)
	}
}
