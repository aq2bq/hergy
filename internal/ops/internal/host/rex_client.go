package host

import (
	"context"
	"encoding/json"

	"github.com/aq2bq/hergy/internal/ops/internal/rexcli"
)

type rexCommand func(context.Context, []byte, ...string) ([]byte, error)

func rexJSON[T any](ctx context.Context, run rexCommand, input any, args ...string) (T, error) {
	var result T
	body, err := json.Marshal(input)
	if err != nil {
		return result, err
	}
	raw, err := run(ctx, body, args...)
	if err != nil {
		return result, err
	}
	err = json.Unmarshal(raw, &result)
	return result, err
}

func (r *Rex) api(method string, input map[string]any) error {
	_, err := rexJSON[json.RawMessage](r.ctx, r.command(), input, "api", "call", "-s", r.session.String(), method, "-")
	return err
}

func (r *Rex) command() rexCommand {
	if r.run == nil {
		return rexcli.Run
	}
	return r.run
}
