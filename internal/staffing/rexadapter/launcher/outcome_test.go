package launcher

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/progress"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/staffing/statefile/sessionlog"
)

func TestSubmitRecordsInitialPromptAndProgress(t *testing.T) {
	instance, member := outcomeMember()
	now := time.Unix(10, 0)
	driver := &promptTerminal{}
	l := testLauncher([]staffing.MemberStart{member}, instance.Observation(), driver, PromptRecording{Command: "up"})
	l.WithWaitClock(func() time.Time { return now }, nil)
	l.place(member.Name.String(), "fixture-pane")

	if err := l.start(&member, staffing.StartupUp{Instance: instance.String(), Command: "hergy up demo"}, "demo", ""); err != nil {
		t.Fatal(err)
	}
	input := driver.input
	if driver.target != member.Name || input.Operation != staffing.PromptInitial || input.Command != "up" ||
		input.Body != member.Prompt ||
		input.Start != statefile.StartFingerprint(member.Kind.String(), member.Args) || input.Env != statefile.EnvFingerprint(member.Env) {
		t.Fatalf("initial prompt to %v = %+v", driver.target, input)
	}
	if driver.clock == nil || !driver.clock().Equal(now) {
		t.Fatal("initial prompt did not use the launcher clock")
	}
	if !slices.Equal(l.started, []string{member.Name.String()}) {
		t.Fatalf("started = %v, want %s", l.started, member.Name)
	}
	requireConfirmedPrompt(t, l, member, progress.StartupPromptReceived)
}

func TestSubmitRecordsResentPromptAndProgress(t *testing.T) {
	instance, member := outcomeMember()
	now := time.Unix(20, 0)
	driver := &promptTerminal{}
	l := testLauncher([]staffing.MemberStart{member}, instance.Observation(), driver, PromptRecording{
		Command: "reprompt",
		Now:     func() time.Time { return now },
	})
	const pane name.PaneID = "fixture-pane"
	l.place(member.Name.String(), pane)
	var notices []staffing.OperationReport
	l.Observe(func(event Event) {
		if event.Report != nil {
			notices = append(notices, event.Report)
		}
	})
	const preamble i18n.AgentText = "Previously: "
	if err := l.submit(&member, pane, staffing.PromptResend, preamble); err != nil {
		t.Fatal(err)
	}
	input := driver.input
	if driver.target != pane || driver.text != preamble+i18n.AgentText(member.Prompt) || input.Operation != staffing.PromptResend ||
		input.Command != "reprompt" || input.Start != "" || input.Env != "" {
		t.Fatalf("resent prompt to %v with %q = %+v", driver.target, driver.text, input)
	}
	if driver.clock == nil || !driver.clock().Equal(now) {
		t.Fatal("resent prompt did not use the recording clock")
	}
	want := staffing.MemberPromptSubmitted{Member: member.Name.String(), Pane: staffing.PaneRef(pane)}
	if len(notices) != 1 || notices[0] != want {
		t.Fatalf("resend notices = %+v, want MemberPromptSubmitted for %s on %s", notices, member.Name, pane)
	}
	requireConfirmedPrompt(t, l, member, progress.PromptResent)
}

func TestSubmitReportsReceiptSaveFailure(t *testing.T) {
	instance, member := outcomeMember()
	saveErr := errors.New("cannot save receipt")
	driver := &promptTerminal{saveErr: saveErr}
	var reported []error
	l := testLauncher([]staffing.MemberStart{member}, instance.Observation(), driver, PromptRecording{
		Command:    "up",
		SaveFailed: func(err error) { reported = append(reported, err) },
	})

	if err := l.submit(&member, member.Name, staffing.PromptInitial, ""); err != nil {
		t.Fatalf("receipt save failure changed the submit outcome: %v", err)
	}
	if !slices.Equal(reported, []error{saveErr}) {
		t.Fatalf("reported = %v, want [%v]", reported, saveErr)
	}
	requireConfirmedPrompt(t, l, member, progress.StartupPromptReceived)
}

func TestSubmitRequiresRecordingCommand(t *testing.T) {
	instance, member := outcomeMember()
	driver := &promptTerminal{saveErr: errors.New("cannot save receipt")}
	var missing PromptRecording
	l := testLauncher([]staffing.MemberStart{member}, instance.Observation(), driver, missing)

	err := l.submit(&member, member.Name, staffing.PromptInitial, "")
	if err == nil || driver.target != nil {
		t.Fatalf("submit with no recording command returned %v and sent to %v with metadata (%q, %q, %q), want error before send", err, driver.target, driver.input.Command, driver.input.Executable, driver.input.Lang)
	}
}

func TestCloseAgentPaneCallsFailureCallbackAfterCloseError(t *testing.T) {
	instance, member := outcomeMember()
	const pane name.PaneID = "fixture-pane"
	now := time.Unix(10, 0)
	recorder := sessionlog.Recorder{
		Log: sessionlog.At(t.TempDir()),
		Run: func() sessionlog.Run {
			return sessionlog.Run{Instance: instance, Generation: "fixture-generation"}
		},
		Now:    func() time.Time { return now },
		Report: func(err error) { t.Fatal(err) },
	}
	closeErr := errors.New("cannot close pane")
	driver := closeRecordingTerminal{downClosingTerminal{close: func(got name.PaneID) error {
		rows, err := recorder.Log.Read(instance)
		if err != nil {
			t.Fatal(err)
		}
		if got != pane || len(rows) != 2 || rows[1].Phase != sessionlog.Closing {
			t.Fatalf("close pane %q with session records %+v, want %q with Closing recorded", got, rows, pane)
		}
		return closeErr
	}}}
	recorder.Start(driver, &member, pane, now, sessionlog.Undelivered)
	l := OnPanes(nil, instance.Observation(), driver, 0)
	l.WithSessions(&recorder)

	if err := l.closeAgentPane(downTarget{name: member.Name.Observation(), pane: pane}); !errors.Is(err, closeErr) {
		t.Fatalf("closeAgentPane = %v, want %v", err, closeErr)
	}
	rows, err := recorder.Log.Read(instance)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[2].Phase != sessionlog.CloseFailed || rows[2].Pane != pane {
		t.Fatalf("session records = %+v, want one CloseFailed for %q after Closing", rows, pane)
	}
}

func outcomeMember() (name.InstanceName, staffing.MemberStart) {
	instance, _ := name.ParseInstanceName("demo")
	short, _ := name.ParseMemberName("lead")
	member, _ := instance.Member(short)
	return instance, staffing.MemberStart{
		Name: member, Short: short.Short(), Kind: agentkind.FromProfile("codex"),
		Args: []string{"--example"}, Env: map[string]string{"MODE": "test"}, Prompt: "Read the plan.",
	}
}

func requireConfirmedPrompt(t *testing.T, l *Launcher, member staffing.MemberStart, state progress.MemberState) {
	t.Helper()
	if got := l.receiptOf(member.Name.String()); got != staffing.ReceiptConfirmed {
		t.Errorf("receipt = %q, want %q", got, staffing.ReceiptConfirmed)
	}
	got, _ := l.ProgressReading()
	if len(got.Members) != 1 || got.Members[0].Name != member.Name.String() || got.Members[0].State != state {
		t.Errorf("member progress = %+v, want %s at %d", got.Members, member.Name, state)
	}
}

type promptTerminal struct {
	Terminal
	target  name.Target
	input   staffing.PromptInput
	text    i18n.AgentText
	clock   func() time.Time
	saveErr error
}

func (*promptTerminal) Begin(name.PaneID, int) error { return nil }

func (d *promptTerminal) SubmitMemberPrompt(target name.Target, input staffing.PromptInput, text i18n.AgentText, clock func() time.Time) (rexadapter.PromptSubmission, error) {
	d.target, d.input, d.text, d.clock = target, input, text, clock
	return rexadapter.PromptSubmission{Result: staffing.ReceiptConfirmed, SaveErr: d.saveErr}, nil
}

type closeRecordingTerminal struct{ downClosingTerminal }

func (closeRecordingTerminal) RetainedSession(name.Target) (rexadapter.Agent, error) {
	return rexadapter.Agent{}, nil
}
