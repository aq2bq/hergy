package app

import (
	"context"
	"errors"
	"testing"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/progress"
	"github.com/aq2bq/hergy/internal/staffing/startrequest"
	"github.com/aq2bq/hergy/internal/staffing/statefile/launchlog"
)

func TestRexStartCancellationAfterFirstConfirmationKeepsItsResult(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	teststate.RexLaunch(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, err := StartTeam(ctx, StartInput{
		Env: serveEnv(t), Now: fixedOpsTime,
		Request: startrequest.Request{Definition: fixtureDefinitionName(),
			Destination: place.ExistingRexSession(teststate.LaunchSession), Timeout: 2000},
		Observe: func(e Event) {
			if e.Progress != nil && e.Progress.Member == "demo-lead" && e.Progress.State == progress.StartupPromptReceived {
				cancel()
			}
		},
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("up after the first receipt = %v", err)
	}
	state := teamState(t, "demo")
	reg := state.Staffing().Registration()
	if reg.Startup != staffing.StartupCancelled || len(reg.Bootstrap) != 1 ||
		reg.Bootstrap[0].Agent.Member.Name != "demo-lead" || reg.Bootstrap[0].Result != staffing.ReceiptConfirmed {
		t.Fatalf("cancelled up = %s, bootstrap = %+v", reg.Startup, reg.Bootstrap)
	}
	if len(state.ReceiptsByName()) != 0 {
		t.Fatalf("cancelled up left unexpected prompt bodies: %+v", state.ReceiptsByName())
	}
	log, err := launchlog.Open()
	if err != nil {
		t.Fatal(err)
	}
	if records, err := log.Read(); err != nil || len(records) != 0 {
		t.Fatalf("cancelled up launch history = %+v, %v", records, err)
	}
}
