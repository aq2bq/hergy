package agentcli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

// Hook wires a turn notification, decodes it, and handles its post-save work.
type Hook struct {
	wire     func(*staffing.MemberStart, string, Here) staffing.Signal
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

// Wire fills the member's turn signal or explains why it has no hook.
func Wire(start *staffing.MemberStart, team string, here Here) {
	signal := staffing.Signal{Skipped: SkippedKind}
	if hook, ok := Lookup(start.Kind).Hook(); ok {
		signal = hook.wire(start, team, here)
	}
	start.Signal = signal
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

// CheckConversation observes the storage used by the hook process. Codex notify
// supplies a thread ID but no distinction between member and internal threads.
func (n Notice) CheckConversation(ctx context.Context) staffing.ConversationCheck {
	ref := staffing.ConversationRef(n.SessionID)
	storage := staffing.ConversationUnknown
	if n.Source == "codex" && ref != "" {
		exists, err := codexConversationExists(ctx, n.SessionID)
		switch {
		case err != nil:
			storage = staffing.ConversationReadFailed
		case exists:
			storage = staffing.ConversationStored
		default:
			storage = staffing.ConversationMissing
		}
	}
	return staffing.CheckConversation(ref, storage)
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
