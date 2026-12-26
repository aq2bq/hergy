package cli

import (
	"context"
	"io"

	"github.com/aq2bq/hergy/internal/settings/environment"

	"github.com/aq2bq/hergy/internal/app"
	"github.com/aq2bq/hergy/internal/options"
)

func runTell(env environment.Env, opts *options.Tell, stdout io.Writer) error {
	_, err := app.Tell(context.Background(), app.TellInput{MemberInput: app.MemberInput{Env: env, Instance: opts.Instance, Member: opts.Member, Dry: opts.Dry, Timeout: options.DefaultTimeoutMS, Observe: func(e app.Event) { _, _ = io.WriteString(stdout, e.Text) }}, From: opts.From, Body: opts.Body})
	return err
}
