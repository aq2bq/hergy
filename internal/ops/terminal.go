package ops

import (
	"context"
	"os"

	"golang.org/x/sys/unix"

	"github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/herdr"
	"github.com/aq2bq/hergy/internal/ops/internal/host"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/words"
)

// terminalForUp selects the terminal only for the start operation.
func terminalForUp(ctx context.Context, in StartInput) (host.Start, error) {
	h := herdrTerminal(ctx, in.Port)
	if _, createsWorkspace := in.Destination.(domainplace.NewHerdrWorkspace); createsWorkspace || !in.RequirePane {
		return host.OnHerdr(h), nil
	}
	leader, err := unix.Getsid(0)
	if err == nil && leader > 0 {
		// Each multiplexer starts its PTY in a new OS session. An outer
		// multiplexer can pass its IDs down, but its PTY has a different leader.
		if pane := CurrentPane(); in.ManagedPane && pane != "" {
			info, err := h.PaneProcessInfo(pane)
			if err == nil && info.ShellPID == leader {
				return host.OnHerdr(h), nil
			}
		}
		if in.Destination == nil {
			if start, err := host.OnRex(ctx, os.Getenv("REX_BLOCK"), leader); err == nil {
				return start, nil
			}
		}
	}
	return host.Start{}, words.Errorf("runtime.managed-pane", i18n.English)
}

// terminalForRun is shared by operations after team resolution. Even for a
// broken definition, down has the state of the selected team.
func terminalForRun(ctx context.Context, state runningstate.State, port Port) (host.Team, error) {
	return host.Open(ctx, state, func() *herdr.Herdr { return herdrTerminal(ctx, port) })
}

func herdrTerminal(ctx context.Context, port Port) *herdr.Herdr {
	return herdr.New(stopPort{Port: portOrDefault(port), ctx: ctx}).WithPromptRecords(transcriptLocations())
}

func currentRexPane() name.PaneID {
	block, err := rexid.ParseBlock(os.Getenv("REX_BLOCK"))
	if err != nil {
		return ""
	}
	return name.PaneID(block.String())
}

func managedCaller(herdrPane bool, pane name.PaneID) bool {
	return (herdrPane && pane != "") || currentRexPane() != ""
}
