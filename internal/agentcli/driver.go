package agentcli

import (
	"context"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/rexclient"
)

// Driver owns how one kind starts and reports its state in Rex.
type Driver struct {
	profile      profileSettings
	instructions systemInstructions
	// checkConversation distinguishes a member's conversation from internal hook threads.
	checkConversation func(context.Context, string) (bool, error)
	doneReply         DoneReply
	plan              func(Invocation) (Program, error)
	forget            func(string, string) error
	entry             launchEntry
	hook              Hook
	transcript        Transcript
	resume            Resume
	rexResume         RexResume
	launchFiles       func(Here) error
	kind              agentkind.Kind
	app               agentkind.RexName
	recovery          LiveRecovery
	ready             func(rexclient.Status, func() (string, error)) (rexclient.Status, error)

	// Registered drivers declare any intentional use of these fallbacks.
	directLaunch bool
	noForget     bool
	noHook       bool
	noRexResume  bool
}

// drivers is ordered for presentation. Each entry owns one integrated kind.
// New kinds get buttons automatically and use the default gray unless .k-<kind> is styled in internal/web/static/profiles-v2.css.
var drivers = [...]struct {
	name string
	Driver
}{
	{"claude", claudeDriver},
	{"codex", codexDriver},
	{"opencode", openCode},
	{"agy", agy},
}

func driverNamed(name string) Driver {
	for _, entry := range drivers {
		if entry.name == name {
			return entry.Driver
		}
	}
	return Driver{}
}

// Lookup returns the driver for kind, including the defaults for other kinds.
func Lookup(kind agentkind.Kind) Driver {
	driver := driverNamed(kind.String())
	driver.kind = kind
	return driver
}

// KindChoice describes a registered agent kind for the editor.
// Keep per-kind facts in the Driver and pass them to the screen through KindChoices.
type KindChoice struct {
	Name     string        `json:"name"`
	Settings ProfileFields `json:"settings,omitzero"`
}

// KindChoices returns the editor's choices in driver registration order.
func KindChoices() []KindChoice {
	kinds := make([]KindChoice, 0, len(drivers))
	for _, entry := range drivers {
		kinds = append(kinds, KindChoice{Name: entry.name, Settings: entry.ProfileFields()})
	}
	return kinds
}

// App is the name the harness reports to Rex.
func (d Driver) App() agentkind.RexName {
	if !d.app.IsZero() {
		return d.app
	}
	return d.kind.RexName()
}

// Ready interprets the matching Rex state, reading the screen only if needed.
func (d Driver) Ready(state rexclient.Status, capture func() (string, error)) (rexclient.Status, error) {
	if d.ready != nil {
		return d.ready(state, capture)
	}
	return state, nil
}

// DoneReply reads the final reply when a driver's done report can end a turn.
type DoneReply func(context.Context, string) (string, error)

// DoneReply reports whether Rex's done status can stand in for a missing hook.
func (d Driver) DoneReply() (DoneReply, bool) { return d.doneReply, d.doneReply != nil }

// LiveRecovery returns the harness-specific way to inspect a running process.
func (d Driver) LiveRecovery() LiveRecovery { return d.recovery }

// LiveRecovery describes the live process and the observations its harness supports.
type LiveRecovery struct {
	process string
	screen  func(string) ScreenObservation
	history func(SessionEnvironment, string, time.Time) TurnHistory
}

// Supported reports whether this harness can be recovered from a live pane.
func (l LiveRecovery) Supported() bool { return l.screen != nil }

// MatchesProcess reports whether the foreground is this harness.
func (l LiveRecovery) MatchesProcess(name string) bool { return l.Supported() && name == l.process }

// ScreenInput describes the text in the agent's input frame.
type ScreenInput uint8

const (
	// ScreenInputUnclear covers an absent frame or unrecognized input.
	ScreenInputUnclear ScreenInput = iota
	// ScreenInputEmpty includes suggested rather than typed text.
	ScreenInputEmpty
	// ScreenInputDraft means the frame contains typed text.
	ScreenInputDraft
)

// ScreenObservation describes what was visible in a capture.
type ScreenObservation struct {
	Question       bool
	Input          ScreenInput
	BackgroundHint bool
	InterruptHint  bool
	CompleteFooter bool
}

// ObserveScreen reads the supported driver's capture.
func (l LiveRecovery) ObserveScreen(screen string) ScreenObservation {
	return l.screen(screen)
}

// TurnHistory observes whether a turn has occurred since this process started.
type TurnHistory interface {
	HadTurn(context.Context) (bool, error)
}

// History starts observing turns for one live process and its conversation.
func (l LiveRecovery) History(start SessionEnvironment, session string, started time.Time) TurnHistory {
	return l.history(start, session, started)
}
