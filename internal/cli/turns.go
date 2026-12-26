package cli

import (
	"context"
	"io"
	"os"

	"github.com/aq2bq/hergy/internal/settings/environment"

	"github.com/aq2bq/hergy/internal/app"
	"github.com/aq2bq/hergy/internal/options"
	"golang.org/x/sys/unix"
)

func runTurns(ctx context.Context, env environment.Env, opts *options.Turns, stdout io.Writer) error {
	return app.WatchTurns(ctx, app.WatchInput{Env: env, Instance: opts.Instance, Log: opts.Log, Width: terminalWidth, Observe: func(e app.Event) { _, _ = io.WriteString(stdout, e.Text) }})
}
func terminalWidth() int {
	ws, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Col == 0 {
		return 100
	}
	return int(ws.Col)
}
