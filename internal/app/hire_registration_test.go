package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/domain/place"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

func TestRexHireRegistrationAtPlacementAndAfterFailure(t *testing.T) {
	for _, tc := range []struct {
		name, marker, contents string
		placed                 bool
	}{
		{"Rex refuses the pane", "fail-run", "demo-helper\n", false},
		{"Agent exits before readiness", "fail-start", "demo-helper\n", true},
		{"Rex refuses the prompt", "fail-prompt-demo-helper", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			receiptTeam(t, f)
			root := teststate.RexLaunch(t)
			env := serveEnv(t)
			startRexTestTeam(t, env, "demo")
			store, err := staffingfile.Open()
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("HERGY_TEST_REGISTRATION_PROBE", store.Path(teamState(t, "demo").Name()))
			writeFile(t, filepath.Join(root, tc.marker), tc.contents)
			in := MemberInput{Env: env, Instance: opsTeam(t, "demo"), Now: fixedOpsTime, Timeout: 2000}
			_, err = Hire(t.Context(), HireInput{MemberInput: in, Name: "helper", From: "a", Purpose: "research", Task: "Read the outline."})
			if err == nil {
				t.Fatal("expected hire to fail")
			}
			var early staffingfile.LegacyRegistration
			if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, "registration-at-run.json"))), &early); err != nil {
				t.Fatal(err)
			}
			request, ok := early.RexAttempts["demo-helper"]
			if !ok || request.ID == "" || request.BlockID != "" || len(early.Workers) != 1 ||
				early.Workers[0].Name != request.Label || !early.Workers[0].Time.Equal(fixedOpsTime()) {
				t.Fatalf("facts at placement = %+v, workers = %+v", request, early.Workers)
			}
			state := teamState(t, "demo")
			a, exists := state.RexAttempt("demo-helper")
			if exists != tc.placed || tc.placed && (a.BlockID == "" || a.ID != request.ID) || (len(state.Workers()) == 1) != tc.placed {
				t.Fatalf("facts after failure = %+v, workers = %+v", a, state.Workers())
			}
			if tc.placed {
				agent, ok := state.Staffing().Agent("demo-helper")
				if !ok || !agent.Ref.Member.Hire.At.Equal(early.Workers[0].Time) {
					t.Fatalf("placement changed the worker's hire reference: %+v", agent.Ref)
				}
			}
			status, statusErr, statusCode := run("status", "demo")
			hireErr := err
			setHireRexCaller(t, root)
			down, downErr, downCode := run("down", "helper")
			t.Logf("hire: %v\nstatus (%d):\n%s%s\ndown (%d):\n%s%s", hireErr, statusCode, status, statusErr, downCode, down, downErr)
			if statusCode != 0 || strings.Contains(status, "demo-helper:") != tc.placed || (downCode == 0) != tc.placed {
				t.Fatalf("unexpected status or down: status %d, down %d", statusCode, downCode)
			}
			if tc.placed && (!strings.Contains(down, "demo-helper") || len(teamState(t, "demo").Workers()) != 0) {
				t.Fatalf("down did not retire the failed hire: %s", down)
			}
		})
	}
}

func TestRexHireRefusesBeforeOpeningPaneWhenRegistrationCannotBeSaved(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to read-only directories")
	}
	f := newFixture(t)
	receiptTeam(t, f)
	root := teststate.RexLaunch(t)
	startRexTestTeam(t, serveEnv(t), "demo")
	setHireRexCaller(t, root)
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	point := store.Path(teamState(t, "demo").Name())
	before := readFile(t, point)
	dir := filepath.Dir(point)
	if err := os.Chmod(dir, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(dir, 0700); err != nil {
			t.Error(err)
		}
	})
	out, stderr, code := run("hire", "helper", "--purpose", "research", "--task", "Read the outline.", "--from", "a", "--team", "demo")
	t.Logf("hire (%d):\n%s%s", code, out, stderr)
	writeError := "cannot save the running team instance state: open " + filepath.Join(dir, ".team-") + "<id>: permission denied"
	temporaryID := regexp.MustCompile(`\.team-[0-9]+`)
	if code != 1 || !strings.Contains(temporaryID.ReplaceAllString(stderr, ".team-<id>"), "error: "+writeError+"\n") ||
		strings.Contains(out, "hired:") {
		t.Fatalf("hire write failure = %d, stdout %q, stderr %q", code, out, stderr)
	}
	up, upErr, upCode := run("up", "demo", "--as", "unsaved")
	t.Logf("up (%d):\n%s%s", upCode, up, upErr)
	if upCode != 1 || !strings.Contains(temporaryID.ReplaceAllString(upErr, ".team-<id>"), "error: The start failed: "+writeError+";") {
		t.Fatalf("up write failure = %d, stdout %q, stderr %q", upCode, up, upErr)
	}
	in := rexIdentityStartInput(t)
	in.Name = "unsaved"
	in.Destination = place.ExistingRexSession(teststate.SecondLaunchSession)
	if _, err := StartInstance(t.Context(), in); err == nil || !strings.Contains(temporaryID.ReplaceAllString(err.Error(), ".team-<id>"), writeError) {
		t.Fatalf("in-process up write failure = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "unsaved.json")); !os.IsNotExist(err) {
		t.Fatalf("up registration after failed write: %v", err)
	}
	if trace := readFile(t, filepath.Join(root, "calls")); strings.Contains(trace, "run demo-helper ") ||
		strings.Contains(trace, "run unsaved-") || readFile(t, point) != before {
		t.Fatal("failed write opened a worker pane or changed the registration")
	}
}

func setHireRexCaller(t *testing.T, root string) {
	t.Helper()
	leader, err := unix.Getsid(0)
	if err != nil || leader <= 0 {
		t.Fatalf("test session leader = %d, %v", leader, err)
	}
	writeFile(t, filepath.Join(root, teststate.LaunchCaller+".process"), `{"child":{"pid":`+strconv.Itoa(leader)+`}}`)
	t.Setenv("REX_BLOCK", teststate.LaunchCaller)
}
