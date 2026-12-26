package cli

import (
	"context"
	"io"

	"github.com/aq2bq/hergy/internal/app"
	"github.com/aq2bq/hergy/internal/options"
)

func runTurnDone(ctx context.Context, opts *options.TurnDone, stdin io.Reader, stdout io.Writer) error {
	var raw []byte
	if opts.Body == "" {
		var err error
		raw, err = io.ReadAll(stdin)
		if err != nil {
			return err
		}
	}
	return app.TurnDone(app.TurnDoneInput{Instance: opts.Instance.String(), Member: opts.Member, Payload: opts.Body, Raw: raw, Context: ctx, Stdout: stdout})
}
