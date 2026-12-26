package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/staffing/rexadapter/launcher"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
)

// Plan is the resolved input shown before an operation starts, or as a dry plan.
type Plan struct {
	Resolved          *Resolved
	Members           []staffing.MemberStart
	Mode              string
	Next              string
	Resume            []display.MemberResume
	RexResumeWarnings []display.RexResumeWarning
}

// Event is the one stream for command output and screen operation state.
// Only adapters choose where to display its text or warning.
type Event struct {
	Applied       *Applied
	Plan          *Plan
	Start         *StartPlan
	Progress      *display.Progress
	Text, Warning string
	Failure       error
	Diagnostics   string
	Cancelled     bool
}

// OperationError marks a failure already emitted as an operation event.
type OperationError struct {
	Err       error
	Cancelled bool
}

func (e *OperationError) Error() string { return e.Err.Error() }
func (e *OperationError) Unwrap() error { return e.Err }

func emit(observe func(Event), event Event) {
	if observe != nil {
		observe(event)
	}
}

type eventWriter struct{ observe func(Event) }

func (w eventWriter) Write(p []byte) (int, error) {
	emit(w.observe, Event{Text: string(p)})
	return len(p), nil
}

func operationDriver(ctx context.Context, r *Resolved) (*rexdriver.Rex, error) {
	state, err := r.runState()
	if err != nil {
		return nil, err
	}
	return rexdriver.Open(ctx, state)
}

func operationLauncher(ctx context.Context, r *Resolved, timeout int, recording launcher.PromptRecording, observe func(Event)) (*launcher.Launcher, error) {
	driver, err := observedOperationDriver(ctx, r, observe)
	if err != nil {
		return nil, err
	}
	recording.Preamble = teamPromptPreamble(r)
	l := launcher.On(r.Starts, r.Instance.Name.Observation(), r.Project, driver, timeout, recording)
	l.WithContext(ctx)
	l.Observe(observeLauncher(observe))
	return l, nil
}

func paneOperations(ctx context.Context, r *Resolved, timeout int, observe func(Event)) (*launcher.PaneOperations, error) {
	driver, err := observedOperationDriver(ctx, r, observe)
	if err != nil {
		return nil, err
	}
	l := launcher.OnPanes(r.Starts, r.Instance.Name.Observation(), driver, timeout)
	l.WithContext(ctx)
	l.Observe(observeLauncher(observe))
	return l, nil
}

func observedOperationDriver(ctx context.Context, r *Resolved, observe func(Event)) (*rexdriver.Rex, error) {
	driver, err := operationDriver(ctx, r)
	if err != nil {
		return nil, err
	}
	emit(observe, Event{Text: pluginNote()})
	return driver, nil
}

func observeLauncher(observe func(Event)) func(launcher.Event) {
	return func(e launcher.Event) {
		if e.Report != nil {
			if text := display.StaffingReport(e.Report); text != "" {
				emit(observe, Event{Text: text})
			}
			return
		}
		emit(observe, Event{Progress: progressOf(e)})
	}
}

// progressOf adapts the launcher while the remaining callers migrate.
func progressOf(e launcher.Event) *display.Progress {
	p := &display.Progress{Stage: display.StaffingStage(e.Stage), Member: e.Member, State: e.State, Pane: e.Pane.String(), TabID: e.TabID, Workspace: e.Workspace, CreatedTab: e.CreatedTab, CreatedPanes: e.CreatedPanes}
	if e.Waiting != nil {
		p.Waiting = &display.Waiting{Member: e.Waiting.Member, Agent: e.Waiting.Agent, Workspace: e.Waiting.Workspace, Tab: e.Waiting.Tab, Pane: e.Waiting.Pane}
	}
	return p
}

func execute(ctx context.Context, l *launcher.Launcher, observe func(Event), transform func(error) error, run func() error) error {
	err := display.StaffingError(run())
	if ctx.Err() != nil || errors.Is(err, launcher.ErrCancelled) {
		var detail bytes.Buffer
		writeMemberProgress(&detail, l, true)
		emit(observe, Event{Cancelled: true, Diagnostics: detail.String()})
		return &OperationError{Err: context.Canceled, Cancelled: true}
	}
	if err == nil {
		return nil
	}
	if transform != nil {
		err = transform(err)
	}
	var detail bytes.Buffer
	writeMemberProgress(&detail, l, false)
	emit(observe, Event{Failure: err, Diagnostics: detail.String()})
	return &OperationError{Err: err}
}

func writeMemberProgress(w io.Writer, l *launcher.Launcher, interrupted bool) {
	reading, waiting := l.ProgressReading()
	for _, line := range display.MemberProgressReport(reading) {
		fmt.Fprintln(w, line)
	}
	if interrupted && waiting != nil {
		fmt.Fprint(w, display.StartupWaitLine(waiting))
	}
}

func warning(observe func(Event), text string) {
	if text != "" {
		emit(observe, Event{Warning: text})
	}
}

var _ io.Writer = eventWriter{}
