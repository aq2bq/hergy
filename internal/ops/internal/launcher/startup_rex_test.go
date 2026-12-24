package launcher

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
	"github.com/aq2bq/hergy/internal/progress"
	"github.com/aq2bq/hergy/internal/staffing/statefile/sessionlog"
)

func TestRexStartupSettlesRepeatedQuestionsOrReportsExit(t *testing.T) {
	for _, label := range []string{"repeated", "exit", "cancel"} {
		t.Run(label, func(t *testing.T) {
			f := newRexLaunch(t)
			f.starts = f.starts[:1]
			f.set(t, "status", "blocked")
			var waits []time.Duration
			f.WithWaitClock(nil, func(wait time.Duration) {
				waits = append(waits, wait)
				if strings.Contains(f.trace(t), "prompt") || len(waits) > 4 {
					t.Fatalf("unexpected bootstrap or wait: %v, %s", waits, f.trace(t))
				}
				switch {
				case label == "exit" && len(waits) == 2:
					f.set(t, f.paneOf("demo-lead").String()+".process", exitedRexProcess)
				case label == "repeated" && len(waits) == 2:
					f.set(t, "status", "blocked")
				default:
					f.set(t, "status", "done")
				}
			})
			if label == "cancel" {
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				f.WithContext(ctx)
			}
			err := f.Boot("hergy up demo")
			if label == "cancel" {
				if !errors.Is(err, ErrCancelled) || strings.Contains(f.trace(t), "prompt") || f.waiting != "" {
					t.Fatalf("cancel = %v, trace = %s, waiting = %q", err, f.trace(t), f.waiting)
				}
				return
			}
			wantWaits := []time.Duration{startupWatchStep, startupSettleFor}
			if label == "repeated" {
				wantWaits = append(wantWaits, startupWatchStep, startupSettleFor)
			}
			if !slices.Equal(waits, wantWaits) || f.waiting != "" {
				t.Fatalf("waits = %v, pending = %q", waits, f.waiting)
			}
			if label == "exit" {
				if err == nil || !strings.Contains(err.Error(), "hergy up demo") ||
					!strings.Contains(err.Error(), "demo-lead") || strings.Contains(f.trace(t), "prompt") {
					t.Fatalf("boot = %v, trace = %s", err, f.trace(t))
				}
				failure := f.Failure(err)
				if failure.Member != "demo-lead" || failure.Panes != 1 || len(failure.Started) != 0 {
					t.Fatalf("failure = %+v", failure)
				}
				return
			}
			if err != nil || !f.Received("demo-lead") || !f.Started("demo-lead") || !f.CreatedPane("demo-lead") {
				t.Fatalf("boot = %v, events = %+v", err, f.events)
			}
			if strings.Count(f.trace(t), "prompt demo-lead") != 1 || strings.Contains(f.trace(t), "focus") {
				t.Fatalf("trace = %s", f.trace(t))
			}
		})
	}
}

func TestRexRefreshStartupReportsWhereToAnswer(t *testing.T) {
	f := newRexLaunch(t)
	f.boot(t)
	old := f.paneOf("demo-lead")
	f.Observe(func(event Event) {
		if event.Member == "demo-lead" && event.State == progress.StartRequested {
			f.set(t, "status", "blocked")
		}
		f.events = append(f.events, event)
	})
	var interrupted bytes.Buffer
	waits := 0
	f.WithWaitClock(nil, func(time.Duration) {
		waits++
		if waits > 2 {
			t.Fatal("refresh stayed blocked after answering")
		}
		f.ReportInterrupted(&interrupted)
		f.set(t, "status", "idle")
	})
	if err := f.Refresh(f.starts[:1], ""); err != nil {
		t.Fatal(err)
	}
	tab := f.tabID()
	for _, want := range []string{tab, "hergy refresh demo-lead"} {
		if !strings.Contains(interrupted.String(), want) {
			t.Errorf("interrupt output lacks %q: %s", want, &interrupted)
		}
	}
	if !slices.ContainsFunc(f.events, func(e Event) bool {
		return e.Waiting != nil && e.Waiting.Tab == "demo" && e.Waiting.Member == "demo-lead" && e.Pane != old && e.Pane != ""
	}) {
		t.Fatalf("replacement waiting event missing: %+v", f.events)
	}
}

func TestRexSessionLogKeepsStartAndCloseBoundaries(t *testing.T) {
	f := newRexLaunch(t)
	f.starts = f.starts[:1]
	f.set(t, "status", "blocked")
	waits := 0
	f.WithWaitClock(nil, func(time.Duration) {
		waits++
		if waits > 2 {
			t.Fatal("startup did not settle")
		}
		records, err := f.log.Read(f.team)
		if err != nil || len(records) != 2 || records[0].Phase != sessionlog.Began || records[1].Phase != sessionlog.Starting {
			t.Fatalf("history before receipt = %v, %v", records, err)
		}
		f.set(t, "status", "idle")
	})
	f.Observe(func(event Event) {
		if event.Member == "demo-lead" && event.State == progress.StartupPromptReceived {
			f.observeSession(t, "first")
		}
	})
	f.boot(t)
	pane := f.paneOf("demo-lead")
	f.observeSession(t, "second")
	if _, err := f.Down(f.starts, "", true); err != nil {
		t.Fatal(err)
	}
	records, err := f.log.Read(f.team)
	if err != nil || len(records) != 3 || records[2].Phase != sessionlog.Started || records[2].Pane != pane ||
		records[2].Reference == nil || records[2].Reference.Value != "first" {
		t.Fatalf("history after receipt and dry close = %v, %v", records, err)
	}
	f.set(t, "fail-close", pane.String())
	if _, err := f.Down(f.starts, "", false); err == nil {
		t.Fatal("down succeeded after Rex rejected the close")
	}
	records, err = f.log.Read(f.team)
	if err != nil || len(records) != 5 || records[3].Phase != sessionlog.Closing || records[4].Phase != sessionlog.CloseFailed ||
		records[3].Reference == nil || records[3].Reference.Value != "second" {
		t.Fatalf("history after refused close = %v, %v", records, err)
	}
}

func (f *rexLaunch) observeSession(t *testing.T, session string) {
	t.Helper()
	store, err := runningstate.Open()
	if err != nil {
		t.Fatal(err)
	}
	run, exists, err := store.Read(f.team)
	if err != nil || !exists {
		t.Fatalf("read run = %v, %v", exists, err)
	}
	attempt, ok := run.RexAttempt("demo-lead")
	block, err := rexid.ParseBlock(attempt.BlockID)
	if err != nil || !ok {
		t.Fatalf("read attempt = %+v, %v", attempt, err)
	}
	if changed, err := store.ObserveRexTurn(f.team, run.Generation().String(), attempt.Label, attempt.ID, attempt.Kind.String(), block, session); err != nil || !changed {
		t.Fatalf("record session = %v, %v", changed, err)
	}
}

func TestStartupNextNamesTheWayOnForEachCommand(t *testing.T) {
	f := newRexLaunch(t)
	member := &f.starts[0]
	for _, tc := range []struct {
		label string
		next  StartupNext
		words string
	}{
		{"up", NextUp("demo", "hergy up demo"), "hergy up demo"},
		{"hire", NextHire(), "hergy hire"},
		{"refresh", NextRefresh(), "hergy refresh demo-lead"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			if command := tc.next.Command(member); !strings.Contains(command, tc.words) {
				t.Errorf("command = %q, want %q", command, tc.words)
			}
			line := tc.next.Line(member, "fixture-tab")
			for _, want := range []string{"fixture-tab", "demo-lead", tc.words} {
				if !strings.Contains(line, want) {
					t.Errorf("interrupt line = %q, want %q", line, want)
				}
			}
		})
	}
}

func TestRexBootReportsExactlyWhatWasLeftAfterStartFailure(t *testing.T) {
	f := newRexLaunch(t)
	f.set(t, "fail-start", "demo-builder")
	err := f.Boot("hergy up demo")
	if err == nil || IsUndelivered(err) {
		t.Fatalf("boot = %v", err)
	}
	if report := f.Failure(err); report.Member != "demo-builder" ||
		!slices.Equal(report.Started, []string{"demo-lead"}) || report.Tab != "demo" || report.Panes != 2 {
		t.Fatalf("failed start = %+v", report)
	}
	if strings.Contains(f.trace(t), "prompt demo-builder") || strings.Contains(f.out.String(), "boot complete") {
		t.Fatalf("boot trace = %s, output = %s", f.trace(t), &f.out)
	}
}

func TestRexQuestionWaitReportsReadFailure(t *testing.T) {
	f := newRexLaunch(t)
	f.starts = f.starts[:1]
	f.set(t, "status", "blocked")
	waits := 0
	f.WithWaitClock(nil, func(wait time.Duration) {
		waits++
		if waits > 2 {
			t.Fatal("startup continued to wait after a read failed")
		}
		if wait == startupSettleFor {
			f.set(t, "fail-view", "yes")
		} else {
			f.set(t, "status", "idle")
		}
	})
	if err := f.Boot("hergy up demo"); err == nil || !strings.Contains(err.Error(), "session.view") ||
		strings.Contains(f.trace(t), "prompt demo-lead") {
		t.Fatalf("boot = %v, trace = %s", err, f.trace(t))
	}
}

func TestRexBootRecordsCompletionOfResumedRun(t *testing.T) {
	f := newRexLaunch(t)
	f.starts = f.starts[:1]
	f.starts[0].Resume = &staffing.Resume{SessionKind: "id", SessionValue: "resume-session", Args: []string{"--resume", "resume-session"}}
	f.boot(t)
	records, err := f.log.Read(f.team)
	if err != nil || len(records) != 4 || records[0].Phase != sessionlog.Began ||
		records[0].PlannedResume["demo-lead"].Value != "resume-session" || records[3].Phase != sessionlog.Booted {
		t.Fatalf("resumed run's history = %+v, %v", records, err)
	}
}

func TestStartupTabNamedWithOnlyOneIdentifier(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		label, id, want string
	}{
		{"", "window-id", "window-id"},
		{"unavailable", "", ""},
		{"demo", "window-id", i18n.Tf("launcher.tab_named", "demo", "window-id")},
	} {
		if got := tabNamed(tc.label, tc.id); got != tc.want {
			t.Errorf("tabNamed(%q, %q) = %q, want %q", tc.label, tc.id, got, tc.want)
		}
	}
}
