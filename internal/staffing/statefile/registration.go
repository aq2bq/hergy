// Package statefile maps registration files to Staffing facts.
package statefile

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/instructions"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/staffing"
)

// Workspace is the workspace chosen before the team instance tab is made.
type Workspace struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// WorkerTemplate keeps the startup template's worker profile fingerprints.
type WorkerTemplate struct {
	From    string `json:"from"`
	Purpose string `json:"purpose"`
	Profile string `json:"profile"`
	Start   string `json:"start"`
	Env     string `json:"env"`
}

// Doc is the full text of a rule document read for a received prompt.
type Doc struct {
	Path  string `json:"path"`
	Layer string `json:"layer"`
	Text  string `json:"text"`
}

// Receipt is one member's latest confirmed body, before a delivery preamble.
// Executable and Lang belong to that receipt: later operations may use other
// prompt-building inputs than the operation that began the team instance.
type Receipt struct {
	Name             string              `json:"name"`
	Short            string              `json:"short"`
	Prompt           string              `json:"prompt"`
	Delivery         instructions.Method `json:"delivery,omitempty"`
	SystemBody       string              `json:"system_instructions,omitempty"`
	Command          string              `json:"command"`
	Time             time.Time           `json:"time"`
	Docs             []Doc               `json:"docs"`
	Start            string              `json:"start"`
	Env              string              `json:"env"`
	Executable       string              `json:"executable"`
	Lang             string              `json:"lang"`
	TurnDestinations []string            `json:"-"`
}

// Worker is a worker hired during this run, independently of prompt receipt.
type Worker struct {
	Name    string    `json:"name"`
	From    string    `json:"from"`
	Purpose string    `json:"purpose"`
	Tab     string    `json:"tab"`
	Time    time.Time `json:"time"`
}

// LegacyRegistration carries the original top-level registration keys.
type LegacyRegistration struct {
	RexAttempts     map[string]RexAttempt `json:"rex_attempts,omitempty"`
	Reserved        bool                  `json:"reserved,omitempty"`
	Backend         string                `json:"backend"`
	Topology        *Topology             `json:"topology,omitempty"`
	Generation      string                `json:"generation"`
	Instance        string                `json:"team"`
	Template        string                `json:"definition"`
	Project         string                `json:"project"`
	Layer           domainplace.Selection `json:"layer"`
	TeamYAML        string                `json:"team_yaml"`
	Workspace       Workspace             `json:"workspace"`
	StartedAt       time.Time             `json:"started_at"`
	Executable      string                `json:"executable"`
	Lang            string                `json:"lang"`
	Members         []Receipt             `json:"members"`
	WorkerTemplates []WorkerTemplate      `json:"worker_definitions"`
	Workers         []Worker              `json:"workers"`
}

// Topology is the existing on-disk shape of the launch's template edits.
type Topology struct {
	Base   string `json:"base"`
	Edited string `json:"edited"`
}

// RexAttempt is an invocation staged before Rex starts its process.
type RexAttempt struct {
	ID                   string           `json:"id"`
	Label                string           `json:"label"`
	Kind                 agentkind.Kind   `json:"kind"`
	BlockID              string           `json:"block_id,omitempty"`
	WindowID             string           `json:"window_id,omitempty"`
	SeenBlockID          string           `json:"seen_block_id,omitempty"`
	SessionID            string           `json:"session_id,omitempty"`
	InitialHire          staffing.HireRef `json:"-"`
	Watcher              bool             `json:"-"`
	ReplayedInstructions bool             `json:"-"`
}

// File writes the public projection alongside the authoritative Staffing facts.
type File struct {
	LegacyRegistration
	Staffing *Facts `json:"staffing,omitempty"`
}

// Facts is the authoritative registration when present. LegacyRegistration
// supplies the wire shape of the common values. The top-level copy is output
// for old processes, never a second source of facts.
type Facts struct {
	LegacyRegistration
	Selected                map[string]string                 `json:"selected_conversations,omitempty"`
	Replacements            map[string]Replacement            `json:"replacements,omitempty"`
	Startup                 string                            `json:"startup,omitempty"`
	Bootstrap               []PromptOutcome                   `json:"bootstrap,omitempty"`
	ReceiptInvocations      map[string]string                 `json:"receipt_invocations,omitempty"`
	ReceiptTurnDestinations map[string][]turnDestination      `json:"receipt_turn_destinations,omitempty"`
	UnconfirmedSystem       map[string]unconfirmedInstruction `json:"unconfirmed_system_instructions,omitempty"`
}

type unconfirmedInstruction struct {
	Receipt
	Destinations []string `json:"turn_destinations"`
	Invocation   string   `json:"invocation"`
	Pane         string   `json:"pane"`
}

// Replacement encodes both sides of an exchange that still owns its old pane.
type Replacement struct {
	Previous RexAttempt `json:"previous"`
	Selected string     `json:"previous_selected,omitempty"`
	Request  string     `json:"request"`
	Stage    uint8      `json:"stage"`
}

// PromptOutcome identifies the invocation independently of the current pane.
type PromptOutcome struct {
	Member     string     `json:"member"`
	HiredAt    *time.Time `json:"hired_at,omitempty"`
	Invocation string     `json:"invocation"`
	Pane       string     `json:"pane"`
	Result     string     `json:"result"`
}

func (o PromptOutcome) restore(launch staffing.LaunchRef) staffing.PromptOutcome {
	member := staffing.MemberRef{Launch: launch, Name: o.Member}
	if o.HiredAt != nil {
		member.Hire = (staffing.Hire{Name: o.Member, Time: *o.HiredAt}).Ref()
	}
	return staffing.PromptOutcome{
		Agent: staffing.AgentRef{Member: member, ID: staffing.InvocationID(o.Invocation), Pane: staffing.PaneRef(o.Pane)}, Result: readReceiptResult(o.Result),
	}
}

func projectPromptOutcome(o staffing.PromptOutcome) PromptOutcome {
	field := PromptOutcome{Member: o.Agent.Member.Name, Invocation: string(o.Agent.ID), Pane: string(o.Agent.Pane), Result: saveReceiptResult(o.Result)}
	if hiredAt := o.Agent.Member.Hire.At; !hiredAt.IsZero() {
		field.HiredAt = &hiredAt
	}
	return field
}

// Read selects exactly one registration and reports whether it has the active backend.
func Read(raw []byte) (*staffing.Launch, bool, error) {
	var outer struct {
		Staffing json.RawMessage `json:"staffing"`
	}
	if err := json.Unmarshal(raw, &outer); err != nil {
		return nil, false, err
	}
	if outer.Staffing == nil {
		var legacy LegacyRegistration
		if err := json.Unmarshal(raw, &legacy); err != nil {
			return nil, false, err
		}
		return ImportLegacy(legacy), legacy.Backend == "rex", nil
	}
	if bytes.Equal(bytes.TrimSpace(outer.Staffing), []byte("null")) {
		return nil, false, errors.New("staffing registration is null")
	}
	var facts Facts
	if err := json.Unmarshal(outer.Staffing, &facts); err != nil {
		return nil, false, err
	}
	current := fromFields(facts.LegacyRegistration)
	if err := readReceiptTurnDestinations(current.Received, facts.ReceiptTurnDestinations); err != nil {
		return nil, false, err
	}
	for i := range current.Received {
		ref := &current.Received[i].Input.Agent
		ref.ID = staffing.InvocationID(facts.ReceiptInvocations[ref.Member.Name])
	}
	if len(facts.UnconfirmedSystem) != 0 {
		current.UnconfirmedSystem = make(map[string]staffing.Receipt, len(facts.UnconfirmedSystem))
		for member, saved := range facts.UnconfirmedSystem {
			receipt := ToReceipt(saved.Receipt)
			receipt.Input.TurnDestinations = saved.Destinations
			receipt.Input.Agent.Member.Launch = current.Ref
			receipt.Input.Agent.ID = staffing.InvocationID(saved.Invocation)
			receipt.Input.Agent.Pane = staffing.PaneRef(saved.Pane)
			current.UnconfirmedSystem[member] = receipt
		}
	}
	current.Startup = readStartupResult(facts.Startup)
	current.Bootstrap = convert(facts.Bootstrap, func(o PromptOutcome) staffing.PromptOutcome { return o.restore(current.Ref) })
	for label, selected := range facts.Selected {
		attempt, ok := current.Invocations[label]
		if ok {
			attempt.Conversation.Selected.Ref = staffing.ConversationRef(selected)
			current.Invocations[label] = attempt
		}
	}
	if len(facts.Replacements) != 0 {
		current.Replacements = make(map[string]staffing.Replacement, len(facts.Replacements))
		for label, saved := range facts.Replacements {
			previous := fromAttempt(saved.Previous)
			previous.Conversation.Selected.Ref = staffing.ConversationRef(saved.Selected)
			current.Replacements[label] = staffing.Replacement{
				Previous: previous, Request: staffing.InvocationID(saved.Request), Stage: readReplacementStage(saved.Stage),
			}
		}
	}
	return staffing.Restore(current), facts.Backend == "rex", nil
}

// ImportLegacy is the single fallback for an older writer's registration.
// Remove it once active runs on every machine have the Staffing field and
// downgrades to a writer that drops it are no longer needed.
func ImportLegacy(old LegacyRegistration) *staffing.Launch {
	return staffing.Restore(fromFields(old))
}

func fromFields(f LegacyRegistration) staffing.Registration {
	out := staffing.Registration{
		Ref: staffing.LaunchRef(f.Generation), Instance: f.Instance, Template: f.Template,
		Place:     staffing.LaunchPlace{Project: f.Project, Layer: string(f.Layer), TeamYAML: f.TeamYAML, Workspace: staffing.Workspace(f.Workspace)},
		StartedAt: f.StartedAt, Executable: f.Executable, Lang: f.Lang, Reserved: f.Reserved,
		WorkerProfilesAtLaunch: convert(f.WorkerTemplates, func(w WorkerTemplate) staffing.WorkerProfileAtLaunch { return staffing.WorkerProfileAtLaunch(w) }),
		Hires:                  convert(f.Workers, func(w Worker) staffing.Hire { return staffing.Hire(w) }),
		Received:               convert(f.Members, ToReceipt),
	}
	if f.Topology != nil {
		topology := staffing.Topology(*f.Topology)
		out.Topology = &topology
	}
	if f.RexAttempts != nil {
		out.Invocations = make(map[string]staffing.Invocation, len(f.RexAttempts))
		watcherLabel := domainname.Observe(f.Instance).Watcher().String()
		for label, a := range f.RexAttempts {
			// The legacy wire format stores the watcher as a kind-less Rex row.
			if label == watcherLabel && a.Label == label && a.ID != "" && a.Kind.IsZero() {
				out.Watcher = staffing.WatcherPlacement{
					Ref: staffing.WatcherRef(a.ID), Label: a.Label, Pane: staffing.PaneRef(a.BlockID), Window: a.WindowID,
				}
			} else {
				out.Invocations[label] = fromAttempt(a)
			}
		}
	}
	return out
}

// FromLaunch builds the authoritative fields and their legacy projection.
func FromLaunch(l *staffing.Launch) File {
	reg := l.Registration()
	old := Project(reg)
	fields := &Facts{LegacyRegistration: old, Startup: saveStartupResult(reg.Startup), Bootstrap: convert(reg.Bootstrap, projectPromptOutcome),
		ReceiptTurnDestinations: projectReceiptTurnDestinations(reg.Received)}
	for _, receipt := range reg.Received {
		ref := receipt.Input.Agent
		if ref.ID != "" {
			if fields.ReceiptInvocations == nil {
				fields.ReceiptInvocations = make(map[string]string)
			}
			fields.ReceiptInvocations[ref.Member.Name] = string(ref.ID)
		}
	}
	if len(reg.UnconfirmedSystem) != 0 {
		fields.UnconfirmedSystem = make(map[string]unconfirmedInstruction, len(reg.UnconfirmedSystem))
		for member, receipt := range reg.UnconfirmedSystem {
			fields.UnconfirmedSystem[member] = unconfirmedInstruction{
				Receipt: FromReceipt(receipt), Destinations: receipt.Input.TurnDestinations,
				Invocation: string(receipt.Input.Agent.ID), Pane: string(receipt.Input.Agent.Pane),
			}
		}
	}
	for label, attempt := range reg.Invocations {
		if attempt.Conversation.Selected.Ref != "" && (attempt.Conversation.ResumeHint != attempt.Conversation.Selected.Ref || attempt.Conversation.SeenPane != "") {
			if fields.Selected == nil {
				fields.Selected = make(map[string]string)
			}
			fields.Selected[label] = string(attempt.Conversation.Selected.Ref)
		}
	}
	if len(reg.Replacements) != 0 {
		old.RexAttempts = maps.Clone(old.RexAttempts)
		fields.Replacements = make(map[string]Replacement, len(reg.Replacements))
		for label, r := range reg.Replacements {
			fields.Replacements[label] = Replacement{
				Previous: FromAttempt(r.Previous), Selected: string(r.Previous.Conversation.Selected.Ref),
				Request: string(r.Request), Stage: saveReplacementStage(r.Stage),
			}
			if current := reg.Invocations[label]; r.Stage == staffing.Replaced && current.ID == r.Request && current.Pane == "" {
				// A v0.17 writer ignores Staffing. Give it the last placed
				// registration while the new invocation is still only a request.
				old.RexAttempts[label] = FromAttempt(r.Previous)
			}
		}
	}
	return File{LegacyRegistration: old, Staffing: fields}
}

// Project makes the original registration keys from the launch's facts.
func Project(l staffing.Registration) LegacyRegistration {
	out := LegacyRegistration{
		Backend: "rex", Generation: string(l.Ref), Instance: l.Instance, Template: l.Template,
		Project: l.Place.Project, Layer: domainplace.Selection(l.Place.Layer), TeamYAML: l.Place.TeamYAML,
		Workspace: Workspace(l.Place.Workspace), StartedAt: l.StartedAt,
		Executable: l.Executable, Lang: l.Lang, Reserved: l.Reserved,
		Members: convert(l.Received, FromReceipt), Workers: convert(l.Hires, func(w staffing.Hire) Worker { return Worker(w) }),
		WorkerTemplates: convert(l.WorkerProfilesAtLaunch, func(w staffing.WorkerProfileAtLaunch) WorkerTemplate { return WorkerTemplate(w) }),
	}
	if l.Topology != nil {
		t := Topology(*l.Topology)
		out.Topology = &t
	}
	if l.Invocations != nil || l.Watcher.Ref != "" {
		out.RexAttempts = make(map[string]RexAttempt, len(l.Invocations))
		for label, attempt := range l.Invocations {
			out.RexAttempts[label] = FromAttempt(attempt)
		}
	}
	if l.Watcher.Ref != "" {
		out.RexAttempts[l.Watcher.Label] = fromWatcher(l.Watcher)
	}
	return out
}

func fromWatcher(w staffing.WatcherPlacement) RexAttempt {
	return RexAttempt{ID: string(w.Ref), Label: w.Label, BlockID: string(w.Pane), WindowID: w.Window, Watcher: true}
}

func fromAttempt(a RexAttempt) staffing.Invocation {
	conversation := staffing.Conversation{SeenPane: staffing.PaneRef(a.SeenBlockID)}
	if a.SeenBlockID != "" {
		conversation.Reported = staffing.ConversationRef(a.SessionID)
	} else {
		conversation.Selected.Ref = staffing.ConversationRef(a.SessionID)
		conversation.ResumeHint = conversation.Selected.Ref
	}
	return staffing.Invocation{
		ID: staffing.InvocationID(a.ID), Label: a.Label, Kind: a.Kind,
		Pane: staffing.PaneRef(a.BlockID), Window: a.WindowID, Conversation: conversation,
	}
}

// FromAttempt projects the original terminal invocation fields.
func FromAttempt(a staffing.Invocation) RexAttempt {
	return RexAttempt{
		ID: string(a.ID), Label: a.Label, Kind: a.Kind,
		BlockID: string(a.Pane), WindowID: a.Window,
		SeenBlockID: string(a.Conversation.SeenPane), SessionID: string(a.Conversation.RexRecorded()),
	}
}

// ToAttempt decodes the terminal fields supplied by the original registration.
func ToAttempt(a RexAttempt) staffing.Invocation { return fromAttempt(a) }

// FromReceipt projects a confirmed prompt in the original file shape.
func FromReceipt(r staffing.Receipt) Receipt {
	input := r.Input
	return Receipt{
		Name: input.Agent.Member.Name, Short: input.Short, Prompt: input.Body, Command: input.Command, Time: r.Time,
		Docs: convert(input.Docs, func(d staffing.RuleText) Doc { return Doc(d) }), Start: input.Start, Env: input.Env,
		Executable: input.Executable, Lang: input.Lang, Delivery: input.Delivery, SystemBody: input.SystemBody,
	}
}

// ToReceipt rebuilds a confirmed prompt from its original file shape.
func ToReceipt(r Receipt) staffing.Receipt {
	return staffing.Receipt{Time: r.Time, Input: staffing.PromptInput{
		Agent: staffing.AgentRef{Member: staffing.MemberRef{Name: r.Name}},
		Short: r.Short, Body: r.Prompt, Command: r.Command,
		Docs: convert(r.Docs, func(d Doc) staffing.RuleText { return staffing.RuleText(d) }), Start: r.Start, Env: r.Env,
		Executable: r.Executable, Lang: r.Lang, Delivery: r.Delivery, SystemBody: r.SystemBody, TurnDestinations: r.TurnDestinations,
	}}
}

func convert[From, To any](original []From, f func(From) To) []To {
	if original == nil {
		return nil
	}
	out := make([]To, len(original))
	for i, v := range original {
		out[i] = f(v)
	}
	return out
}
