package agentcli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"
)

// Hook wires a turn notification, decodes it, and handles its post-save work.
type Hook struct {
	wire     func(LaunchInput, string, Here) Signal
	match    func(hookFields) hookMatch
	decode   func(context.Context, hookFields) (string, string, error)
	after    func(SavedTurn)
	response string
}

type hookMatch uint8

const (
	noHookMatch hookMatch = iota
	implicitHook
	explicitSource
	nativeEvent
)

type hookFields map[string]json.RawMessage

func hookValue[T any](fields hookFields, key string) T {
	var value T
	_ = json.Unmarshal(fields[key], &value)
	return value
}

func (fields hookFields) text(key string) string { return hookValue[string](fields, key) }

// Hook reports whether a driver's turns are wired into hergy.
func (d Driver) Hook() (Hook, bool) { return d.hook, d.hook.wire != nil }

// Signal contains the driver arguments and environment that wire a turn hook.
type Signal struct {
	Wired   bool
	Args    []string
	Env     map[string]string
	Skipped string
}

// Wire returns the hook additions or the reason this driver did not wire them.
func Wire(start LaunchInput, teamInstance string, here Here) Signal {
	if hook, ok := Lookup(start.Kind).Hook(); ok {
		return hook.wire(start, teamInstance, here)
	}
	return Signal{Skipped: SkippedKind}
}

// ErrNoPayload is turn-done's answer when the harness handed it nothing.
var ErrNoPayload = errors.New("no payload")

// ErrNotATurn excludes notifications that do not complete the member's turn.
var ErrNotATurn = errors.New("not the member's turn")

// Notice is one decoded notification. The reply and session reference are
// independent: older hooks can supply a reply without a usable ID.
type Notice struct {
	Source, Text, SessionID string
	Response                string
}

// DecodeTurn reads the wire payload once and uses its hook's decoder. Old
// hooks are identified by their native event or explicit source.
func DecodeTurn(ctx context.Context, arg string, stdin []byte) (Notice, error) {
	raw := []byte(arg)
	if arg == "" {
		raw = bytes.TrimSpace(stdin)
	}
	if len(raw) == 0 {
		return Notice{}, ErrNoPayload
	}
	var fields hookFields
	if err := json.Unmarshal(raw, &fields); err != nil {
		return Notice{}, err
	}
	source, rank := "unknown", noHookMatch
	if explicit := fields.text("source"); explicit != "" {
		source, rank = explicit, explicitSource
	}
	for _, driver := range drivers {
		if hook, ok := driver.Hook(); ok && hook.match != nil {
			if priority := hook.match(fields); priority > rank {
				source, rank = driver.name, priority
			}
		}
	}
	notice := Notice{Source: source}
	if hook, ok := driverNamed(source).Hook(); ok {
		notice.Response = hook.response
		var err error
		notice.Text, notice.SessionID, err = hook.decode(ctx, fields)
		return notice, err
	}
	notice.Text = fields.text("last_assistant_message")
	if rank == noHookMatch {
		notice.Text += fields.text("last-assistant-message")
	}
	return notice, nil
}

// ConversationObservation is the result of an optional native storage read.
type ConversationObservation struct {
	SessionID string
	Checked   bool
	Found     bool
	Err       error
}

// ObserveConversation reads native storage when the driver needs to
// distinguish a reported conversation from an internal thread.
func (n Notice) ObserveConversation(ctx context.Context) ConversationObservation {
	observation := ConversationObservation{SessionID: n.SessionID}
	if check := driverNamed(n.Source).checkConversation; check != nil && n.SessionID != "" {
		observation.Checked = true
		observation.Found, observation.Err = check(ctx, n.SessionID)
	}
	return observation
}

// SavedTurn carries the resulting association and the original argument for
// post-save hooks. Recorded is false for outdated or unregistered invocations.
type SavedTurn struct {
	StateDir, Attempt, SessionID, Argument string
	Recorded                               bool
	At                                     time.Time
}

// AfterTurn calls the hook's post-save behavior, if any.
func (n Notice) AfterTurn(saved SavedTurn) {
	if hook, ok := driverNamed(n.Source).Hook(); ok && hook.after != nil {
		hook.after(saved)
	}
}
