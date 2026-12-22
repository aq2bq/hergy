package host

import (
	"context"
	"encoding/json"

	"github.com/aq2bq/hergy/internal/ops/internal/host/internal/rexcmd"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
)

type rexCommand func(context.Context, []byte, ...string) ([]byte, error)

func (r *Rex) call(method string, input, out any) error {
	_, err := rexFromControl(r, func(call func(string, any, any) error) (struct{}, error) {
		return struct{}{}, call(method, input, out)
	})
	return err
}

func rexQuery(ctx context.Context, method string, input, out any) error {
	return (&Rex{ctx: ctx}).call(method, input, out)
}

func rexFromControl[T any](r *Rex, read func(func(string, any, any) error) (T, error)) (T, error) {
	if r.query != nil {
		return read(func(method string, input, out any) error { return r.query(r.ctx, method, input, out) })
	}
	var empty T
	endpoint, err := rexcmd.Endpoint(r.ctx)
	if err != nil {
		return empty, err
	}
	feed, err := attachRex(r.ctx, endpoint, rexid.Session{})
	if err != nil {
		return empty, err
	}
	defer feed.control.close()
	return read(func(method string, input, out any) error {
		return feed.call(r.ctx, method, input, out)
	})
}

func (r *Rex) api(method string, input map[string]any) error {
	if r.run != nil {
		body, err := json.Marshal(input)
		if err != nil {
			return err
		}
		_, err = r.run(r.ctx, body, "api", "call", "-s", r.session.String(), method, "-")
		return err
	}
	id := r.session.String()
	block, _ := input["block_id"].(string)
	switch method {
	case "session.focus_block":
		return rexcmd.Focus(r.ctx, id, block)
	case "block.close":
		return rexcmd.CloseBlock(r.ctx, id, block)
	case "session.set_window_label":
		return rexcmd.NameWindow(r.ctx, id, input["window_id"].(string), input["label"].(string))
	case "session.resize_pane":
		return rexcmd.Resize(r.ctx, id, input["direction"].(string), input["before_block_id"].(string), input["after_block_id"].(string), input["ratio"].(float64))
	default:
		return ErrUnbound
	}
}
