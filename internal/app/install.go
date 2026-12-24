package app

import (
	"context"
	"errors"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
	"github.com/aq2bq/hergy/internal/statefile"
)

// RexInstallation is the state of the managed Rex resume configuration.
type RexInstallation = rexrules.Installation

func localRexRuleContext() (harness.Here, error) {
	state, err := statefile.DefaultDir()
	if err != nil {
		return harness.Here{}, i18n.Errorf("install.error.check")
	}
	return harness.Here{Bin: executable(), StateDir: state}, nil
}

func managedRexRuleSet(here harness.Here) []rexrules.Rule {
	return append(harness.RexResumeRules(here), watcherRule(here.Bin))
}

func managedRexRules() ([]byte, error) {
	here, err := localRexRuleContext()
	if err != nil {
		return nil, err
	}
	return rexrules.Lua(managedRexRuleSet(here)), nil
}

func rexInstaller() rexrules.Installer {
	return rexrules.Installer{Check: rexrules.CheckConfig, Generation: rexclient.RexConfigGeneration, Reload: rexclient.ReloadRexConfig}
}

// InstalledRex reads the resume rules hergy manages.
func InstalledRex(ctx context.Context) (RexInstallation, error) {
	desired, err := managedRexRules()
	if err != nil {
		return RexInstallation{}, err
	}
	got, err := rexInstaller().Inspect(ctx, desired)
	return got, installError(err)
}

// InstallRex installs or previews the configuration for the local Rex server.
func InstallRex(ctx context.Context, dry bool) (RexInstallation, error) {
	desired, err := managedRexRules()
	if err != nil {
		return RexInstallation{}, err
	}
	got, err := rexInstaller().Install(ctx, desired, dry)
	return got, installError(err)
}

func installError(err error) error {
	if err == nil {
		return nil
	}
	var failure *rexrules.InstallProblem
	if !errors.As(err, &failure) {
		return i18n.Errorf("install.error.check")
	}
	switch failure.Code {
	case "check", "reload":
		return i18n.Errorf("install.error." + failure.Code)
	case "include":
		return i18n.Errorf("install.error.include", failure.Path, rexrules.IncludeLine)
	default:
		return i18n.Errorf("install.error."+failure.Code, failure.Path)
	}
}
