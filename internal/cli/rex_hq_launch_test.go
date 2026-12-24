package cli

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/display"

	"github.com/aq2bq/hergy/internal/app"
	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/display/hqprogress"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
)

func TestRexHQLaunchReturnsItsFirstStepThenReportsPartialFailure(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	writeFile(t, filepath.Join(root, "fail-start"), "demo-builder\n")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	reader := app.NewReader(app.ReaderInput{Env: serveEnv(t), Context: ctx, Launches: &hqprogress.Store{}})
	defer reader.Close()

	launch, err := reader.StartLaunch(display.HQLaunchIn{
		Project: domainplace.Input(f.proj), Definition: "demo", Place: "project",
		Workspace: display.HQWorkspaceIn{ID: teststate.LaunchSession},
	})
	if err != nil {
		t.Fatal(err)
	}
	if launch.Phase != "starting" || len(launch.Steps) == 0 || launch.Steps[0].Text != i18n.T("progress.stage.creating_tab") {
		t.Errorf("the accepted launch omitted its initial step: %+v", launch)
	}
	for ctx.Err() == nil {
		state, exists := reader.LaunchState(launch.ID)
		if !exists {
			t.Fatal("the accepted launch disappeared before reporting its result")
		}
		switch state.Phase {
		case "failed":
			wantCLIContains(t, state.Error, "demo-builder failed to start", "Started: demo-lead", "Left behind:", "hergy down demo")
			return
		case "done", "cancelled":
			t.Fatalf("the partial start finished as %q: %+v", state.Phase, state)
		}
		// Let the asynchronous launch progress without a fixed delay.
		runtime.Gosched()
	}
	t.Fatalf("launch %s did not report its failure: %v", launch.ID, ctx.Err())
}
