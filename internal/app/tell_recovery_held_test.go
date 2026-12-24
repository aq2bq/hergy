package app

import (
	"encoding/json"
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

func TestRexTellClaimsItHeldAMessageForAnExitedAgentNeedingHelp(t *testing.T) {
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
		{Agent: agent.Ref, Presence: recovery.Exited},
	}}
	var record recovery.Record
	record.Step(reading.Generation(), "before-restart", watcher.now, []recovery.Observation{
		{Agent: agent.Ref, Presence: recovery.Live, Report: recovery.ReadyReport},
	})
	record.Step(reading.Generation(), observed.Instance, watcher.now, observed.Recovery)
	watcher.now = watcher.now.Add(recovery.ShellGrace)
	request := record.Step(reading.Generation(), observed.Instance, watcher.now, observed.Recovery)
	if request == nil || record.PrepareConversation(*request, false, staffing.ConversationCheck{}, nil) {
		t.Fatal("expected recovery to require help after finding no conversation")
	}
	watch := &recoveryfile.Watch{Path: recoveryfile.Path(dir, "demo"), Record: record}
	if err := watch.Save(); err != nil {
		t.Fatal(err)
	}
	watcher.w.recovery = &turnRecovery{watch: watch}
	block := testDemoRexBlockID(t, "demo-lead")
	if err := os.Remove(filepath.Join(root, block)); err != nil {
		t.Fatal(err)
	}
	watcher.w.tick(witnessedTurnExits(observed)...)

	stdout, stderr, code := run("tell", "lead", "Read the outline.", "--team", "demo", "--lang", "en")
	t.Logf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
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
	t.Logf("saved note = %s", raw)
	if note.From != "" || note.To != "lead" || note.Body != "From the human: Read the outline." || note.At.IsZero() {
		t.Fatalf("saved note = %+v", note)
	}

	watcher.now = note.At.Add(time.Second)
	watcher.w.tick()
	team, _, err := turnfile.ReadTeam(watcher.w.watch.Path)
	if err != nil || team == nil {
		t.Fatalf("read saved watcher state: team=%v err=%v", team, err)
	}
	member := team.NamedMember("lead")
	if member == nil || len(member.Box()) != 0 {
		t.Fatalf("exited recipient unexpectedly has boxed work: %v", member)
	}
	handoffs := team.Record().Handoffs
	if len(handoffs) != 1 || handoffs[0].State != turntaking.ReturnedToOutside {
		t.Fatalf("handoffs after tell = %v", handoffs)
	}
	message := handoffs[0].Message
	if message == nil || message.State != turntaking.Undelivered || !strings.Contains(message.Text, "Read the outline.") {
		t.Fatalf("message after tell = %v", message)
	}
	t.Logf("box size = %d, handoff = ReturnedToOutside, message = Undelivered (%q)", len(member.Box()), message.Text)
}
