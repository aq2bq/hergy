package app

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/display"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing/startrequest"
	"github.com/aq2bq/hergy/internal/words"
	"golang.org/x/sys/unix"
)

func TestRexCLIAndScreenRejectANameThatIsRunning(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	pid, err := unix.Getsid(0)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, teststate.LaunchCaller+".process"), `{"child":{"pid":`+strconv.Itoa(pid)+`}}`)
	t.Setenv("REX_BLOCK", teststate.LaunchCaller)
	trace := filepath.Join(root, "calls")
	before := readFile(t, trace)
	want := words.Errorf("up.name-taken", i18n.English, "demo").Error()
	if _, stderr, code := run("up", "demo", "--as", " demo "); code == 0 || !strings.Contains(stderr, want) {
		t.Errorf("CLI name conflict = %d %s", code, stderr)
	}
	reader := newActivityRead(env)
	reader.now = fixedOpsTime
	_, err = reader.StartLaunch(display.HQLaunchIn{Definition: "demo", Name: " demo ", Place: "project", Workspace: display.HQWorkspaceIn{ID: teststate.LaunchSession}})
	refusal, ok := errors.AsType[*display.HQError](err)
	if !ok || refusal.Status != 409 || refusal.At != "name" || !strings.Contains(refusal.Error(), want) ||
		readFile(t, trace) != before {
		t.Fatalf("screen name conflict = %v", err)
	}
	rule, ok := errors.AsType[*words.Refusal](err)
	if !ok || rule.Rule != "up.name-taken" {
		t.Fatalf("screen name conflict rule = %+v, want up.name-taken (error %v)", rule, err)
	}
}

func TestRexUpCanReplaceARegisteredLaunchOnlyAfterReadingItsTabAbsent(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	old := teamState(t, "demo")
	for _, a := range old.RexAttempts() {
		if err := os.Remove(filepath.Join(root, a.BlockID)); err != nil {
			t.Fatal(err)
		}
	}
	window := old.RexAttempts()[0].WindowID
	if err := os.Remove(filepath.Join(root, window)); err != nil {
		t.Fatal(err)
	}

	failView := filepath.Join(root, "fail-view")
	writeFile(t, failView, "unreadable")
	in := StartInput{Env: env, Now: fixedOpsTime, Request: startrequest.Request{
		Definition: fixtureDefinitionName(), Name: "demo", Destination: place.ExistingRexSession(teststate.LaunchSession), Timeout: 2000,
	}}
	if _, err := StartTeam(t.Context(), in); err == nil {
		t.Fatal("up accepted an unreadable layout as absent")
	}
	if unchanged := teamState(t, "demo"); unchanged.Generation() != old.Generation() {
		t.Fatal("unreadable layout changed the registered generation")
	}
	if err := os.Remove(failView); err != nil {
		t.Fatal(err)
	}
	startRexTestTeam(t, env, "demo")
	if replacement := teamState(t, "demo"); replacement.Generation() == old.Generation() {
		t.Fatal("up reused the old generation after observing an absent tab")
	}
}
