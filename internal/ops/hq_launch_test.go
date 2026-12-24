package ops

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/teststate"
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
	_, err = reader.StartLaunch(HQLaunchIn{Definition: "demo", Name: " demo ", Place: "project", Workspace: HQWorkspaceIn{ID: teststate.LaunchSession}})
	refusal, ok := errors.AsType[*HQError](err)
	if !ok || refusal.Status != 409 || refusal.At != "name" || !strings.Contains(refusal.Error(), want) ||
		readFile(t, trace) != before {
		t.Fatalf("screen name conflict = %v", err)
	}
	rule, ok := errors.AsType[*words.Refusal](err)
	if !ok || rule.Rule != "up.name-taken" {
		t.Fatalf("screen name conflict rule = %+v, want up.name-taken (error %v)", rule, err)
	}
}
