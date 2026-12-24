package cli

import (
	"context"
	"io"

	"github.com/aq2bq/hergy/internal/settings/environment"

	"github.com/aq2bq/hergy/internal/ops"
	"github.com/aq2bq/hergy/internal/options"
)

func runTell(env environment.Env, opts *options.Tell, stdout io.Writer) error {
	_, err := ops.Tell(context.Background(), ops.TellInput{MemberInput: ops.MemberInput{Env: env, Team: opts.Team, Member: opts.Member, Dry: opts.Dry, Timeout: options.DefaultTimeoutMS, Observe: func(e ops.Event) { _, _ = io.WriteString(stdout, e.Text) }}, From: opts.From, Body: opts.Body})
	return err
}
