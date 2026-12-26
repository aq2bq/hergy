package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/recovery"
	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexfixture"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	"github.com/aq2bq/hergy/internal/staffing/startrequest"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/statefile"
)

func TestRexCommandsAfterInterruptedUp(t *testing.T) {
	for _, tc := range []struct {
		checkpoint, status string
		closed             int
	}{
		{"reserved", "no team instances are running", 0},
		{"block created but not registered", "no team instances are running", 0},
		{"block registered before tab name", "team instance: demo", 1},
		{"tab named before publish", "team instance: demo", 1},
	} {
		t.Run(tc.checkpoint, func(t *testing.T) {
			newFixture(t)
			mustRun(t, "new", "demo")
			root := teststate.RexLaunch(t)
			in := rexIdentityStartInput(t)
			r, err := resolveStart(in)
			if err != nil {
				t.Fatal(err)
			}
			store, err := staffingfile.Open()
			if err != nil {
				t.Fatal(err)
			}
			start, err := rexdriver.InSession(t.Context(), teststate.LaunchSession)
			if err != nil {
				t.Fatal(err)
			}
			workspace := staffingfile.Workspace{ID: teststate.LaunchSession}
			driver, generation, err := start.Begin(store, r.ModelInstanceName(), launchFacts(in.Env, r, workspace, in.Now), "", staffing.LaunchDown{})
			if err != nil {
				t.Fatal(err)
			}
			first := &r.Starts[0]
			var block, window string
			// Leave the registration at the checkpoint an abrupt interruption
			// would leave behind, before the normal startup finalizer runs.
			switch tc.checkpoint {
			case "block created but not registered":
				if _, err := store.StageMemberStart(r.ModelInstanceName(), generation, first.Name.String(), first.Kind, staffing.ConversationSelection{}); err != nil {
					t.Fatal(err)
				}
				window, block = startUnregisteredRexIdentityBlock(t, root, first)
			case "block registered before tab name", "tab named before publish":
				refuseName := tc.checkpoint == "block registered before tab name"
				if refuseName {
					writeFile(t, filepath.Join(root, "fail-window-label"), "yes\n")
				}
				pane, err := driver.OpenTab(teststate.LaunchSession, "demo", first, nil, func(id string) { window = id })
				if (err != nil) != refuseName || window == "" || pane.String() == "" {
					t.Fatalf("OpenTab = %s, %s, %v", window, pane, err)
				}
				block = pane.String()
			}
			if block != "" && tc.checkpoint != "tab named before publish" {
				// The fake lists a created window once its title file exists.
				writeFile(t, filepath.Join(root, window), "untitled\n")
			}
			saved := teamState(t, "demo")
			attempt, attempted := saved.RexAttempt(first.Name.String())
			if saved.Generation() != generation || !saved.Staffing().Registration().Reserved ||
				attempted != (block != "") || len(saved.Staffing().PlanDown().Panes()) != tc.closed ||
				(tc.closed == 0 && attempt.BlockID != "") || (tc.closed == 1 && attempt.BlockID != block) {
				t.Fatalf("reservation at checkpoint = %+v, attempt = %+v", saved.Staffing().Registration(), attempt)
			}
			trace := filepath.Join(root, "calls")
			before := calls(t, trace)
			if out := mustRun(t, "status", "--lang", "en"); !strings.Contains(out, tc.status) {
				t.Fatalf("status = %s, want %q", out, tc.status)
			}
			_, err = StartInstance(t.Context(), in)
			if !rexIdentityReservedRefusal(err) || calls(t, trace) != before {
				t.Fatalf("retry up = %v, want a reservation refusal with down guidance; Rex calls = %s", err, calls(t, trace))
			}
			if current := teamState(t, "demo"); current.Generation() != generation {
				t.Fatalf("retry displaced reservation %s with %s", generation, current.Generation())
			}
			downRexIdentityBaseline(t, in, tc.closed)
			if block != "" {
				_, err := os.Stat(filepath.Join(root, block))
				if (tc.closed == 1 && !os.IsNotExist(err)) || (tc.closed == 0 && err != nil) {
					t.Fatalf("pane after down = %v", err)
				}
			}
		})
	}
}

func TestRexUpReservationCreatesNoRecoveryRows(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	retry := rexIdentityStartInput(t)
	first := retry
	var reserved staffing.LaunchRef
	var retryErr error
	first.Observe = func(e Event) {
		if reserved != "" || e.Progress == nil || e.Progress.Stage != i18n.T("progress.stage.creating_tab") {
			return
		}
		saved := teamState(t, "demo")
		reserved = saved.Generation()
		if !saved.Staffing().Registration().Reserved || len(saved.RexAttempts()) != 0 ||
			calls(t, filepath.Join(root, "calls")) != "" {
			t.Fatalf("up before placing the first pane = %+v", saved.Staffing().Registration())
		}
		// Reserving the generation does not register a member for Recovery.
		requireNoRecoveryRows(t, saved.Name().String())
		_, retryErr = StartInstance(t.Context(), retry)
		requireNoRecoveryRows(t, saved.Name().String())
	}
	if _, err := StartInstance(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	if reserved == "" || !rexIdentityReservedRefusal(retryErr) {
		t.Fatalf("overlapping up: reserved %q, retry = %v", reserved, retryErr)
	}
	saved := teamState(t, "demo")
	if saved.Generation() != reserved || saved.Staffing().Registration().Reserved || len(saved.Staffing().PlanDown().Panes()) != 3 {
		t.Fatalf("completed launch = %+v", saved.Staffing().Registration())
	}
	if out := mustRun(t, "status", "demo", "--lang", "en"); !strings.Contains(out, "demo-lead: idle") {
		t.Fatalf("status after the first up completed = %s", out)
	}
	if _, err := StartInstance(t.Context(), retry); err == nil || !strings.Contains(err.Error(), "is already running") {
		t.Fatalf("up after the first launch completed = %v", err)
	}
	downRexIdentityBaseline(t, retry, 2)
}

func TestRexDownOfReservationCreatesNoRecoveryRows(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	in := rexIdentityStartInput(t)
	stopped := false
	in.Observe = func(e Event) {
		if stopped || e.Progress == nil || e.Progress.Stage != i18n.T("progress.stage.creating_tab") {
			return
		}
		// A reservation with no members can be ended before its first pane.
		requireNoRecoveryRows(t, "demo")
		downRexIdentityBaseline(t, in, 0)
		stopped = true
	}
	_, err := StartInstance(t.Context(), in)
	if !stopped || err == nil || !strings.Contains(err.Error(), "team run changed") {
		t.Fatalf("interrupted up = %v, down ran = %v", err, stopped)
	}
	if trace := calls(t, filepath.Join(root, "calls")); trace != "" {
		t.Fatalf("up reached Rex after losing its reservation: %s", trace)
	}
	requireNoRecoveryRows(t, "demo")
}

func TestRexFailedChildStartupRetiresItsRelation(t *testing.T) {
	for _, cancelStart := range []bool{false, true} {
		t.Run(fmt.Sprintf("cancel=%t", cancelStart), func(t *testing.T) {
			f := newFixture(t)
			mustRun(t, "new", "demo")
			root := teststate.RexLaunch(t)
			if err := teststate.Write(teststate.Instance{Name: "studio", Template: "demo", Project: f.proj}); err != nil {
				t.Fatal(err)
			}
			parent := teamState(t, "studio").Run()
			in := rexIdentityStartInput(t)
			r, err := resolveStart(in)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			start, err := rexdriver.InSession(ctx, teststate.LaunchSession)
			if err != nil {
				t.Fatal(err)
			}
			store, err := staffingfile.Open()
			if err != nil {
				t.Fatal(err)
			}
			var observed bool
			in.Observe = func(e Event) {
				if e.Progress == nil || e.Progress.Stage != i18n.T("progress.stage.creating_panes") {
					return
				}
				child := teamState(t, "demo")
				relations, err := store.Relations()
				if _, linked := relations.Between(parent, child.Run()); err != nil || !linked || !child.Staffing().Reserved() {
					t.Fatalf("child before prompting: linked=%t, reserved=%t, err=%v", linked, child.Staffing().Reserved(), err)
				}
				observed = true
				if cancelStart {
					cancel()
				}
			}
			if !cancelStart {
				writeFile(t, filepath.Join(root, "fail-start"), r.Starts[0].Name.String()+"\n")
			}
			launch := StartPlan{Resolved: r, Workspace: WorkspaceInfo{ID: teststate.LaunchSession}, parent: parent}
			err = bootHere(ctx, in, &Plan{Resolved: r}, launch, start)
			if !observed || err == nil || errors.Is(err, context.Canceled) != cancelStart {
				t.Fatalf("child startup: observed=%t, err=%v", observed, err)
			}
			if current, err := store.Relations(); err != nil || len(current.All()) != 0 {
				t.Fatalf("relation after interrupted startup = %v, %v", current.All(), err)
			}
			if child := teamState(t, "demo"); child.Staffing().Reserved() {
				t.Fatal("child with panes is still reserved after startup ended")
			}
		})
	}
}

func requireNoRecoveryRows(t *testing.T, instance string) {
	t.Helper()
	dir, err := statefile.DefaultDir()
	if err != nil {
		t.Fatal(err)
	}
	var record recovery.Record
	if err := recoveryfile.Load(recoveryfile.Path(dir, instance), &record); err != nil || len(record.Members) != 0 {
		t.Fatalf("recovery rows for %q = %+v, err = %v", instance, record.Members, err)
	}
}

func TestRexUpRefusesARegistrationChangedDuringItsFinalPaneRead(t *testing.T) {
	for _, change := range []string{"another up reserves the name", "apply adds a pane"} {
		t.Run(change, func(t *testing.T) {
			newFixture(t)
			mustRun(t, "new", "demo")
			root := teststate.RexLaunch(t)
			in := rexIdentityStartInput(t)
			startRexTestTeam(t, in.Env, "demo")
			previous := teamState(t, "demo")
			lead := requireRexIdentityAttempt(t, previous, "demo-lead")
			window, err := rexid.ParseWindow(lead.WindowID)
			if err != nil {
				t.Fatal(err)
			}
			block, err := rexid.ParseBlock(teststate.LaunchCaller)
			if err != nil {
				t.Fatal(err)
			}
			for _, pane := range previous.Staffing().PlanDown().Panes() {
				if err := os.Remove(filepath.Join(root, string(pane))); err != nil {
					t.Fatal(err)
				}
			}
			store, err := staffingfile.Open()
			if err != nil {
				t.Fatal(err)
			}
			resolved, err := resolveStart(in)
			if err != nil {
				t.Fatal(err)
			}
			facts := launchFacts(in.Env, resolved, previous.Launch().Workspace, in.Now)
			absent, _ := previous.Staffing().PlanDown().CheckClosed(nil, time.Time{}, time.Time{})
			changeRegistration := func() error {
				if change == "another up reserves the name" {
					_, err := store.Reserve(previous.Name(), facts, previous.Generation(), absent)
					return err
				}
				attempt, err := store.NewRexAttempt(previous.Name(), previous.Generation(), "demo-new", lead.Kind)
				if err != nil {
					return err
				}
				return store.PlaceRexAttempt(previous.Name(), previous.Generation(), attempt, window, block)
			}
			var beforeBoot atomic.Bool
			changed := make(chan error, 1)
			in.Observe = func(event Event) {
				if event.Start != nil {
					beforeBoot.Store(true)
				}
			}
			rexfixture.RexSocket(t, func(request rexfixture.RexRequest) string {
				switch request.Method {
				case "session.attach_all", "session.list":
					return fmt.Sprintf(`{"sessions":[{"session_id":%q,"label":"launch-fixture"}]}`, teststate.LaunchSession)
				case "session.view":
					return fmt.Sprintf(`{"session_id":%q,"label":"launch-fixture","windows":[]}`, request.Payload.Session)
				case "target.resolve":
					if beforeBoot.Swap(false) {
						changed <- changeRegistration()
					}
					return `{"results":[{"status":"not_found"}]}`
				}
				return ""
			})
			trace := filepath.Join(root, "calls")
			before := calls(t, trace)
			_, err = StartInstance(t.Context(), in)
			select {
			case changeErr := <-changed:
				if changeErr != nil {
					t.Fatal(changeErr)
				}
			default:
				t.Fatal("up did not reach the final pane read")
			}
			if change == "another up reserves the name" {
				if !rexIdentityReservedRefusal(err) || !teamState(t, "demo").Staffing().Reserved() {
					t.Fatalf("reserved launch refusal = %v", err)
				}
			} else {
				saved := requireRexIdentityAttempt(t, teamState(t, "demo"), "demo-new")
				if err == nil || !strings.Contains(err.Error(), "is already running") || saved.BlockID != block.String() {
					t.Fatalf("occupied launch refusal = %v, new pane = %+v", err, saved)
				}
			}
			if calls(t, trace) != before {
				t.Fatalf("a refused up changed Rex: %s", calls(t, trace))
			}
		})
	}
}

func TestRexUpRefusesUnreadableStateBeforeBoot(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	in := rexIdentityStartInput(t)
	in.Observe = func(event Event) {
		if event.Start != nil {
			path := filepath.Join(os.Getenv("XDG_STATE_HOME"), "hergy", "teams", "demo.json")
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			writeFile(t, path, "{")
		}
	}
	_, err := StartInstance(t.Context(), in)
	if err == nil || !strings.Contains(err.Error(), "cannot save the running team instance state") {
		t.Fatalf("up with unreadable state = %v", err)
	}
	if trace := calls(t, filepath.Join(root, "calls")); trace != "" {
		t.Fatalf("up reached Rex after reading invalid state: %s", trace)
	}
}

func rexIdentityReservedRefusal(err error) bool {
	if err == nil {
		return false
	}
	text := err.Error()
	return (strings.Contains(text, "reserved") || strings.Contains(text, "starting")) && strings.Contains(text, "hergy down")
}

func rexIdentityStartInput(t *testing.T) StartInput {
	t.Helper()
	return StartInput{Env: serveEnv(t), Now: fixedOpsTime, Request: startrequest.Request{
		Template: fixtureTemplateName(), Destination: place.ExistingRexSession(teststate.LaunchSession), Timeout: 2000}}
}

// Call the same Rex start adapter with the test executable, then leave its
// returned identifiers unwritten to reproduce an interruption before placement.
func startUnregisteredRexIdentityBlock(t *testing.T, root string, member *staffing.MemberStart) (string, string) {
	t.Helper()
	window, block, err := rexclient.StartBlock(rexclient.BlockStart{Cwd: member.Cwd, Label: member.Name.String()},
		[]string{"fixture-agent"}, nil, func(cwd, label, _, _ string, _ float64, program []string) ([]byte, error) {
			args := []string{"-S", "fixture", "run", "-s", teststate.LaunchSession, "-c", cwd, "--label", label, "--json", "--"}
			return exec.CommandContext(t.Context(), filepath.Join(root, "rex"), append(args, program...)...).CombinedOutput()
		})
	if err != nil {
		t.Fatal(err)
	}
	return window.String(), block.String()
}

func downRexIdentityBaseline(t *testing.T, in StartInput, members int) {
	t.Helper()
	target, err := ResolveDown(downInput("demo"))
	if err != nil {
		t.Fatal(err)
	}
	result, err := DownInstance(t.Context(), DownInput{Env: in.Env, Target: target, Timeout: 2000})
	if err != nil || result.Closed.Members != members {
		t.Fatalf("down closed %+v, err = %v", result.Closed, err)
	}
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, found, err := store.Read(fixtureDemoTeam()); err != nil || found {
		t.Fatalf("registration after down: found=%t, err=%v", found, err)
	}
}
