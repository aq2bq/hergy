package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/aq2bq/hergy/internal/app"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/options"
)

func runInstall(ctx context.Context, opts *options.Install, stdout io.Writer) error {
	var result app.RexInstallation
	var err error
	switch opts.Target {
	case options.InstallRex:
		result, err = app.InstallRex(ctx, opts.Dry)
	case "":
		result, err = app.InstalledRex(ctx)
	}
	if err != nil {
		return err
	}
	if opts.Dry && len(result.Changes) != 0 {
		for _, path := range result.Changes {
			fmt.Fprintln(stdout, i18n.Tf("install.would_write", path))
		}
		return nil
	}
	fmt.Fprintln(stdout, i18n.Tf("install.rex_row", result.RulePath, i18n.T("install.state."+string(result.State))))
	return nil
}
