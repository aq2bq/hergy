package ops

import (
	"context"
	"os"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/herdr"
	"github.com/aq2bq/hergy/internal/ops/internal/host"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/words"
)

// terminalForUp is the proposed StartTeam selection point after dry planning.
// Explicit workspace starts (WebUI) keep their existing Herdr transport.
// StartTeam will switch to this path once the Rex adapter can actually boot.
func terminalForUp(ctx context.Context, in StartInput) (host.Start, error) {
	if in.Workspace.Current {
		if block, present := os.LookupEnv("REX_BLOCK"); present {
			if block == "" {
				return host.Start{}, host.ErrUnbound
			}
			return host.OnRex(ctx, name.PaneID(block)), nil
		}
	}
	if in.RequirePane && (!in.ManagedPane || CurrentPane() == "") {
		return host.Start{}, words.Errorf("runtime.managed-pane", i18n.English)
	}
	return host.OnHerdr(herdrTerminal(ctx, in.Port)), nil
}

// terminalForRun is shared by operations after team resolution. Even for a
// broken definition, down has the state of the selected team.
func terminalForRun(ctx context.Context, state runningstate.State, port Port) (host.Team, error) {
	return host.Open(ctx, state, func() *herdr.Herdr { return herdrTerminal(ctx, port) })
}

func herdrTerminal(ctx context.Context, port Port) *herdr.Herdr {
	return herdr.New(stopPort{Port: portOrDefault(port), ctx: ctx}).WithPromptRecords(transcriptLocations())
}
