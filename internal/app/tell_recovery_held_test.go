package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/recovery"
	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/statefile"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func newTellRecoveryFixture(t *testing.T, presence recovery.Presence, needsHelp, closePane bool) (*turnsFixture, string) {
	t.Helper()
	watcher := newTurnsFixture(t)
	newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	reading := teamState(t, "demo")
	agent, ok := reading.Staffing().Agent("demo-lead")
	if !ok {
		t.Fatal("missing registered recipient")
	}
	watcher.w.generation = reading.Generation()
	dir, err := statefile.DefaultDir()
	if err != nil {
		t.Fatal(err)
	}
	watcher.w.tells = turnfile.TellDir(dir, "demo")
	observed := turnObservation{Run: reading, Instance: teststate.LaunchInstance, Recovery: []recovery.Observation{
		{Agent: agent.Ref, Presence: presence},
	}}
	var record recovery.Record
	record.Step(reading.Generation(), "before-restart", watcher.now, []recovery.Observation{
		{Agent: agent.Ref, Presence: recovery.Live, Report: recovery.ReadyReport},
	})
	record.Step(reading.Generation(), observed.Instance, watcher.now, observed.Recovery)
	if needsHelp {
		if presence == recovery.Live {
			watcher.now = watcher.now.Add(recovery.ReportGrace)
			record.Step(reading.Generation(), observed.Instance, watcher.now, observed.Recovery)
		} else {
			requireRecoveryHelp(t, &record, observed, watcher.now.Add(recovery.ShellGrace))
		}
		if phase := record.Members[agent.Ref.Member.Name]; !hasRecoveryPhase[recovery.NeedsPersonPhase](phase) {
			t.Fatalf("recipient recovery phase = %+v", phase)
		}
	}
	watch := &recoveryfile.Watch{Path: recoveryfile.Path(dir, "demo"), Record: record}
	if err := watch.Save(); err != nil {
		t.Fatal(err)
	}
	watcher.w.recovery = &turnRecovery{watch: watch}
	block := testDemoRexBlockID(t, "demo-lead")
	if closePane {
		if err := os.Remove(filepath.Join(root, block)); err != nil {
			t.Fatal(err)
		}
	} else if presence == recovery.Exited {
		writeFile(t, filepath.Join(root, block+".process"), `{"last_exit":{"exit_code":0}}`)
	}
	watcher.w.tick(witnessedTurnExits(observed)...)
	return watcher, root
}

func requireRecoveryHelp(t *testing.T, record *recovery.Record, observed turnObservation, at time.Time) {
	t.Helper()
	request := record.Step(observed.Run.Generation(), observed.Instance, at, observed.Recovery)
	if request == nil || record.PrepareConversation(*request, false, staffing.ConversationCheck{}, nil) {
		t.Fatal("expected recovery to require help after finding no conversation")
	}
}

func TestRexTellRejectsAnExitedAgentNeedingHelpWithoutRecordingAHandoff(t *testing.T) {
	for _, tc := range []struct {
		label         string
		closePane     bool
		locatorFailed bool
		hint          string
	}{
		{label: "pane still present", hint: " From another managed pane, run hergy refresh demo-lead --team demo to restart the member."},
		{label: "pane gone", closePane: true, hint: " From another managed pane, run hergy apply demo-lead --team demo to start the member."},
		{label: "pane lookup failed", closePane: true, locatorFailed: true},
	} {
		t.Run(tc.label, func(t *testing.T) {
			watcher, root := newTellRecoveryFixture(t, recovery.Exited, true, tc.closePane)
			if !tc.closePane {
				writeFile(t, filepath.Join(root, "no-status-demo-lead"), "")
			}
			if tc.locatorFailed {
				writeFile(t, filepath.Join(root, "fail-resolve"), testDemoRexBlockID(t, "demo-lead"))
			}
			want := "demo-lead has exited and will not restart automatically. The message was not held." + tc.hint
			in := TellInput{MemberInput: MemberInput{Env: serveEnv(t), Instance: opsTeam(t, "demo"), Member: "lead"}, Body: "Read the outline."}
			result, err := Tell(t.Context(), in)
			if err == nil || err.Error() != want || result.Queued {
				t.Fatalf("in-process tell = %+v, %v, want %q without a queue entry", result, err, want)
			}

			stdout, stderr, code := run("tell", "lead", "Read the outline.", "--team", "demo", "--lang", "en")
			want = "error: " + want + "\n"
			if code != 1 || stdout != "" || stderr != want {
				t.Fatalf("tell = exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, want)
			}
			entries, err := os.ReadDir(watcher.w.tells)
			if len(entries) != 0 || (err != nil && !errors.Is(err, os.ErrNotExist)) {
				t.Fatalf("tell notes = %v, %v", entries, err)
			}
			watcher.w.tick()
			assertTellRecoveryWork(t, watcher, 0, 0)
		})
	}
}

func TestRexTellHoldsWorkForALiveAgentNeedingHelp(t *testing.T) {
	for _, tc := range []struct{ name, marker string }{
		{"without status", "no-status-demo-lead"},
		{"blocked", "fail-prompt-demo-lead"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			watcher, root := newTellRecoveryFixture(t, recovery.Live, true, false)
			writeFile(t, filepath.Join(root, tc.marker), "")
			runHeldTell(t, watcher)
			watcher.w.tick()
			assertTellRecoveryWork(t, watcher, 1, 1)
		})
	}
}

func TestRexTellQueuesForALiveRecipientInProcess(t *testing.T) {
	watcher, root := newTellRecoveryFixture(t, recovery.Live, true, false)
	writeFile(t, filepath.Join(root, "fail-prompt-demo-lead"), "")
	in := TellInput{MemberInput: MemberInput{Env: serveEnv(t), Instance: opsTeam(t, "demo"), Member: "lead"},
		Body: "Read the outline.", Now: func() time.Time { return watcher.now }}
	recoveryPath := watcher.w.recovery.watch.Path
	if err := os.Rename(recoveryPath, recoveryPath+".held"); err != nil {
		t.Fatal(err)
	}
	if result, err := Tell(t.Context(), in); err == nil || result.Queued {
		t.Fatalf("tell without a recovery record = %+v, %v", result, err)
	}
	if err := os.Rename(recoveryPath+".held", recoveryPath); err != nil {
		t.Fatal(err)
	}
	queued, err := Tell(t.Context(), in)
	if err != nil || !queued.Queued {
		t.Fatalf("in-process tell = %+v, %v", queued, err)
	}
	watcher.now = watcher.now.Add(time.Second)
	watcher.w.tick()
	assertTellRecoveryWork(t, watcher, 1, 1)
}

func TestRexTellRetainsUndeliveredWorkWhenARecipientStopsRecovering(t *testing.T) {
	watcher, _ := newTellRecoveryFixture(t, recovery.Exited, false, true)
	runHeldTell(t, watcher)
	watcher.w.tick()
	assertTellRecoveryWork(t, watcher, 1, 1)

	reading := teamState(t, "demo")
	agent, _ := reading.Staffing().Agent("demo-lead")
	observed := turnObservation{Run: reading, Instance: teststate.LaunchInstance, Recovery: []recovery.Observation{
		{Agent: agent.Ref, Presence: recovery.Exited},
	}}
	requireRecoveryHelp(t, &watcher.w.recovery.watch.Record, observed, watcher.now.Add(recovery.ShellGrace))
	watcher.now = watcher.now.Add(recovery.ShellGrace)
	watcher.w.tick()
	record := assertTellRecoveryWork(t, watcher, 0, 1)
	handoff := record.Handoffs[0]
	message := handoff.Message
	if handoff.State != turntaking.ReturnedToOutside || message == nil || message.State != turntaking.Undelivered ||
		message.Text != "From the human: Read the outline." {
		t.Fatalf("held handoff after recovery gives up = %v, message = %v", handoff, message)
	}
}

func runHeldTell(t *testing.T, watcher *turnsFixture) {
	t.Helper()
	stdout, stderr, code := run("tell", "lead", "Read the outline.", "--team", "demo", "--lang", "en")
	const held = "demo-lead is recovering after the Rex restart; the message is held and delivered when it is back\n"
	if code != 0 || stderr != "" || stdout != held {
		t.Fatalf("tell = exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	entries, err := os.ReadDir(watcher.w.tells)
	if err != nil || len(entries) != 1 {
		t.Fatalf("tell notes = %v, %v", entries, err)
	}
	raw := readFile(t, filepath.Join(watcher.w.tells, entries[0].Name()))
	var note turnfile.Tell
	if err := json.Unmarshal([]byte(raw), &note); err != nil {
		t.Fatal(err)
	}
	if note.From != "" || note.To != "lead" || note.Body != "From the human: Read the outline." || note.At.IsZero() {
		t.Fatalf("saved note = %+v", note)
	}
	watcher.now = note.At.Add(time.Second)
}

func assertTellRecoveryWork(t *testing.T, watcher *turnsFixture, box, handoffs int) turntaking.InstanceRecord {
	t.Helper()
	team, _, err := turnfile.ReadInstance(watcher.w.watch.Path)
	if err != nil || team == nil {
		t.Fatalf("read saved watcher state: team=%v err=%v", team, err)
	}
	record := team.Record()
	member := team.NamedMember("lead")
	if member == nil || len(member.Box()) != box || len(record.Handoffs) != handoffs {
		t.Fatalf("recipient = %v, handoffs = %v, want box size %d and %d handoffs", member, record.Handoffs, box, handoffs)
	}
	return record
}

func TestRexRecoveryCommandsForAnExitedRecipient(t *testing.T) {
	for _, tc := range []struct {
		label     string
		closePane bool
		args      []string
		wantCode  int
	}{
		{"refresh with pane", false, []string{"refresh", "demo-lead", "--team", "demo"}, 0},
		{"refresh without pane", true, []string{"refresh", "demo-lead", "--team", "demo"}, 1},
		{"apply without pane", true, []string{"apply", "demo-lead", "--team", "demo"}, 0},
	} {
		t.Run(tc.label, func(t *testing.T) {
			_, root := newTellRecoveryFixture(t, recovery.Exited, true, tc.closePane)
			before, _ := teamState(t, "demo").RexAttempt("demo-lead")
			t.Setenv("REX_BLOCK", testDemoRexBlockID(t, "demo-builder"))
			trace := filepath.Join(root, "calls")
			prompts := strings.Count(readFile(t, trace), "prompt demo-lead")
			stdout, stderr, code := run(tc.args...)
			t.Logf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
			if code != tc.wantCode {
				t.Fatalf("exit = %d, want %d", code, tc.wantCode)
			}
			after, ok := teamState(t, "demo").RexAttempt("demo-lead")
			if !ok || (after.ID != before.ID) != (code == 0) {
				t.Fatalf("recipient placement before = %+v, after = %+v", before, after)
			}
			if code == 0 {
				if after.BlockID == "" || after.BlockID == before.BlockID ||
					strings.Count(readFile(t, trace), "prompt demo-lead") != prompts+1 {
					t.Fatalf("restarted recipient = %+v", after)
				}
			}
		})
	}
}
