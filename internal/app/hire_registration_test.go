package app

import (
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/aq2bq/hergy/internal/app/teststate"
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
			in := MemberInput{Env: env, Team: opsTeam(t, "demo"), Now: fixedOpsTime, Timeout: 2000}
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
			leader, err := unix.Getsid(0)
			if err != nil || leader <= 0 {
				t.Fatalf("test session leader = %d, %v", leader, err)
			}
			writeFile(t, filepath.Join(root, teststate.LaunchCaller+".process"), `{"child":{"pid":`+strconv.Itoa(leader)+`}}`)
			t.Setenv("REX_BLOCK", teststate.LaunchCaller)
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
