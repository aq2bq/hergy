// Package staffing owns a running team instance's registration and invocation decisions.
package staffing

import (
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
)

// LaunchRef identifies one up-to-down lifetime by its saved generation.
type LaunchRef string

func (r LaunchRef) String() string { return string(r) }

// InvocationID identifies one invocation across process restarts.
type InvocationID string

// PaneRef identifies the terminal pane used for an invocation.
type PaneRef string

// ConversationRef identifies a conversation in an agent's native storage.
type ConversationRef string

// HireRef is the identity on the worker's saved hire row. An agent replacement
// does not change the row. UTC normalization removes clock and location data.
type HireRef struct {
	Name string
	At   time.Time
}

// MemberRef identifies a team instance's member or one worker hire in a launch.
type MemberRef struct {
	Launch LaunchRef
	Name   string
	Hire   HireRef
}

// AgentRef binds an invocation and pane to the member participation.
type AgentRef struct {
	Member MemberRef
	ID     InvocationID
	Pane   PaneRef
}

// Workspace records where the launch was placed.
type Workspace struct {
	ID, Label string
}

// WorkerProfileAtLaunch records the profile and its fingerprints at up.
// Apply compares this snapshot with current settings. Hire uses current settings.
type WorkerProfileAtLaunch struct {
	From, Purpose, Profile, Start, Env string
}

// Hire is one worker's participation in a launch.
type Hire struct {
	Name, From, Purpose, Tab string
	Time                     time.Time
}

// Ref is empty when the row does not prove the identity of the hire.
func (h Hire) Ref() HireRef {
	if h.Name == "" || h.Time.IsZero() {
		return HireRef{}
	}
	return HireRef{Name: h.Name, At: h.Time.UTC()}
}

// RuleText is a rule document included in a prompt.
type RuleText struct {
	Path, Layer, Text string
}

// Receipt holds the input that was confirmed and the time of its report.
// The wire format dates from before invocation references and saves the member name.
type Receipt struct {
	Input PromptInput
	Time  time.Time
}

// Topology tracks the starting templates and subsequent edits to the team instance.
type Topology struct {
	Base, Edited string
}

// LaunchPlace records the template's project and the team instance's workspace.
type LaunchPlace struct {
	Project, Layer, TeamYAML string
	Workspace                Workspace
}

// Registration is the detached set of facts used when restoring a Launch.
type Registration struct {
	Ref                    LaunchRef
	Instance, Template     string
	Place                  LaunchPlace
	StartedAt              time.Time
	Executable, Lang       string
	Reserved               bool
	Topology               *Topology
	WorkerProfilesAtLaunch []WorkerProfileAtLaunch
	Hires                  []Hire
	Received               []Receipt
	// UnconfirmedSystem keeps installed system instructions apart from confirmed chat.
	UnconfirmedSystem map[string]Receipt
	Watcher           WatcherPlacement
	Invocations       map[string]Invocation
	Replacements      map[string]Replacement
	Startup           StartupResult
	Bootstrap         []PromptOutcome
}

// Launch owns the team instance's registration for one up-to-down lifetime.
type Launch struct{ registration Registration }

// Restore rebuilds a launch from detached registration facts.
func Restore(reg Registration) *Launch { return &Launch{registration: reg.clone()} }

// Ref is the generation of this launch.
func (l *Launch) Ref() LaunchRef { return l.registration.Ref }

// Registration returns a detached snapshot for persistence.
func (l *Launch) Registration() Registration { return l.registration.clone() }

func (r Registration) clone() Registration {
	r.WorkerProfilesAtLaunch = slices.Clone(r.WorkerProfilesAtLaunch)
	r.Hires = slices.Clone(r.Hires)
	r.Received = slices.Clone(r.Received)
	for i := range r.Received {
		r.Received[i] = r.Received[i].clone()
	}
	r.UnconfirmedSystem = maps.Clone(r.UnconfirmedSystem)
	for member, receipt := range r.UnconfirmedSystem {
		r.UnconfirmedSystem[member] = receipt.clone()
	}
	r.Invocations = maps.Clone(r.Invocations)
	r.Replacements = maps.Clone(r.Replacements)
	r.Bootstrap = slices.Clone(r.Bootstrap)
	if r.Topology != nil {
		t := *r.Topology
		r.Topology = &t
	}
	return r
}

// Publish releases the startup reservation after the team instance tab is placed.
func (l *Launch) Publish() { l.registration.Reserved = false }

// SetTopology records the template changes observed for this launch.
func (l *Launch) SetTopology(topology *Topology) { l.registration.Topology = topology }

// Receive updates the latest confirmed prompt for each addressed member.
func (l *Launch) Receive(receipts []Receipt, operation PromptOperation) {
	for _, receipt := range receipts {
		label := receipt.Input.Agent.Member.Name
		index := slices.IndexFunc(l.registration.Received, func(member Receipt) bool {
			return member.Input.Agent.Member.Name == label
		})
		installed, unconfirmed := l.unconfirmedSystem(label)
		if operation == PromptResend && unconfirmed {
			installed.Input.Agent = receipt.Input.Agent
			installed.Input.Command = receipt.Input.Command
			installed.Input.Operation = operation
			receipt.Input = installed.Input
		} else if operation != PromptInitial {
			previous := installed
			if !unconfirmed && index >= 0 {
				previous = l.registration.Received[index]
			}
			if operation == PromptResend && previous.Input.SystemBody != "" {
				// A chat resend leaves the installed rules and their baseline intact.
				continue
			}
			receipt.Input.Start, receipt.Input.Env = previous.Input.Start, previous.Input.Env
			if operation == PromptResend {
				receipt.Input.Delivery = previous.Input.Delivery
			}
		}
		delete(l.registration.UnconfirmedSystem, label)
		receipt = receipt.clone()
		if index >= 0 {
			l.registration.Received[index] = receipt
		} else {
			l.registration.Received = append(l.registration.Received, receipt)
		}
	}
}

func (r Receipt) clone() Receipt {
	r.Input.Docs = slices.Clone(r.Input.Docs)
	r.Input.TurnDestinations = slices.Clone(r.Input.TurnDestinations)
	return r
}

// Hire records one worker participation with its own hire time.
func (l *Launch) Hire(worker Hire) {
	index := slices.IndexFunc(l.registration.Hires, func(current Hire) bool { return current.Name == worker.Name })
	if index < 0 {
		l.registration.Hires = append(l.registration.Hires, worker)
		return
	}
	l.registration.Hires[index] = worker
}

// RemoveHire clears the worker and the registrations held for it.
func (l *Launch) RemoveHire(name string) {
	l.registration.Hires = slices.DeleteFunc(l.registration.Hires, func(worker Hire) bool { return worker.Name == name })
	delete(l.registration.Invocations, name)
	delete(l.registration.Replacements, name)
}

// Member builds the member identity from the launch and any current hire.
func (l *Launch) Member(name string) MemberRef {
	for _, worker := range l.registration.Hires {
		if worker.Name == name {
			return MemberRef{Launch: l.Ref(), Name: name, Hire: worker.Ref()}
		}
	}
	return MemberRef{Launch: l.Ref(), Name: name}
}

// ConversationSelection is the conversation chosen before the invocation starts.
type ConversationSelection struct{ Ref ConversationRef }

// ConversationStorage describes the result of reading native conversation storage.
type ConversationStorage uint8

// Unknown storage is distinct from an authoritative absence.
const (
	ConversationUnknown ConversationStorage = iota
	ConversationStored
	ConversationMissing
	ConversationReadFailed
)

// ConversationCheck binds a storage result to the conversation it checked.
type ConversationCheck struct {
	ref     ConversationRef
	storage ConversationStorage
}

// CheckConversation records what the storage adapter observed for one conversation.
func CheckConversation(ref ConversationRef, storage ConversationStorage) ConversationCheck {
	return ConversationCheck{ref: ref, storage: storage}
}

// Ref identifies the conversation checked.
func (c ConversationCheck) Ref() ConversationRef { return c.ref }

// Storage reports the outcome of the lookup.
func (c ConversationCheck) Storage() ConversationStorage { return c.storage }

// Stored requires a known conversation and a positive lookup.
func (c ConversationCheck) Stored() bool { return c.ref != "" && c.storage == ConversationStored }

// Conversation distinguishes what was selected from what the invocation reported.
type Conversation struct {
	Selected   ConversationSelection
	Reported   ConversationRef
	SeenPane   PaneRef
	ResumeHint ConversationRef // the session written to the terminal resume record at placement
}

// Active prefers the invocation's report and falls back to the selection.
func (c Conversation) Active() ConversationRef {
	if c.Reported != "" {
		return c.Reported
	}
	return c.Selected.Ref
}

// RexRecorded is the conversation projected in the original invocation record.
func (c Conversation) RexRecorded() ConversationRef {
	if c.SeenPane != "" {
		return c.Reported
	}
	return c.ResumeHint
}

// ResumeObservation distinguishes a chosen resume record, a successful read
// without a chosen conversation, and a failed read.
type ResumeObservation struct {
	Chosen    ConversationRef
	ReadError error
}

// ForRecovery selects the conversation to resume after a Rex restart.
func (c Conversation) ForRecovery(observed ResumeObservation) (ConversationRef, error) {
	if observed.ReadError != nil {
		return "", observed.ReadError
	}
	if observed.Chosen != "" {
		return observed.Chosen, nil
	}
	return c.Active(), nil
}

// Invocation is the persisted registration. A pane-less invocation is a
// request with an assigned ID, before placement has been confirmed.
type Invocation struct {
	ID           InvocationID
	Label        string
	Kind         agentkind.Kind
	Pane         PaneRef
	Window       string
	Conversation Conversation
}

// Agent is one invocation placed in a pane.
type Agent struct {
	Ref          AgentRef
	Kind         agentkind.Kind
	Conversation Conversation
}

// StartRequest records the assigned identity before a process is placed.
type StartRequest struct {
	Member MemberRef
	ID     InvocationID
	Kind   agentkind.Kind
	Resume ConversationSelection
}

// Agent returns a member's currently placed invocation, if any.
func (l *Launch) Agent(name string) (Agent, bool) {
	i, ok := l.registration.Invocations[name]
	if !ok || i.Pane == "" {
		return Agent{}, false
	}
	return Agent{AgentRef{l.Member(name), i.ID, i.Pane}, i.Kind, i.Conversation}, true
}

// CurrentAgent resolves a reference against the current launch and placement.
func (l *Launch) CurrentAgent(ref AgentRef) (Agent, bool) {
	agent, ok := l.Agent(ref.Member.Name)
	if !ok || agent.Ref != ref {
		return Agent{}, false
	}
	return agent, true
}

// HiredWorker reads the hire recorded for the given label.
func (l *Launch) HiredWorker(label string) (Hire, bool) {
	for _, hire := range l.registration.Hires {
		if hire.Name == label {
			return hire, true
		}
	}
	return Hire{}, false
}

// AgentAt matches a terminal observation to the currently placed invocation.
func (l *Launch) AgentAt(label string, id InvocationID, pane PaneRef) (Agent, bool) {
	current, ok := l.Agent(label)
	if !ok || id == "" || current.Ref.ID != id || current.Ref.Pane != pane {
		return Agent{}, false
	}
	return current, true
}

// ErrRunChanged reports that a planned operation targets a stale registration.
var ErrRunChanged = errors.New("team run changed")

// ReplacementStage describes a single exchange of invocations.
type ReplacementStage uint8

// The old pane is held until the new placement is settled.
const (
	ReplacingPane ReplacementStage = iota + 1
	CleanupPending
	// Replaced records that the previous pane has been confirmed gone.
	Replaced
)

// Replacement records the old invocation and the request replacing it.
type Replacement struct {
	Previous Invocation
	Request  InvocationID
	Stage    ReplacementStage
}

// ReplacementResult is the close outcome of a recorded exchange.
type ReplacementResult struct {
	replacement Replacement
	current     AgentRef
}

// Valid reports whether there was an exchange to settle.
func (r ReplacementResult) Valid() bool { return r.replacement.Request != "" }

// Replacement describes the exchange whose close outcome was recorded.
func (r ReplacementResult) Replacement() Replacement { return r.replacement }

// Current identifies the registered agent after the exchange.
func (r ReplacementResult) Current() AgentRef { return r.current }

// Invocation returns the requested or placed invocation for a member.
func (l *Launch) Invocation(label string) (Invocation, bool) {
	i, ok := l.registration.Invocations[label]
	return i, ok
}

// ReplacementRequest is usable once on the launch that issued it.
type ReplacementRequest struct {
	owner    *Launch
	previous AgentRef
	used     *bool
}

// Valid reports whether the issued request remains unused.
func (r ReplacementRequest) Valid() bool { return r.owner != nil && r.used != nil && !*r.used }

// Agent identifies the current registration for which the request was issued.
func (r ReplacementRequest) Agent() AgentRef { return r.previous }

// RequestReplacement checks that the old agent can still be replaced without
// closing the caller's pane. An empty caller is an operation outside a pane.
func (l *Launch) RequestReplacement(previous AgentRef, caller PaneRef) (ReplacementRequest, error) {
	a, ok := l.Agent(previous.Member.Name)
	if !ok || a.Ref != previous || l.registration.Replacements[previous.Member.Name].Request != "" {
		return ReplacementRequest{}, ErrRunChanged
	}
	if CheckReplacementPane(a.Ref.Pane, caller, false) == ReplacementOwnPane {
		return ReplacementRequest{}, ErrReplacementOwnPane
	}
	return ReplacementRequest{owner: l, previous: previous, used: new(bool)}, nil
}

// BeginReplacement consumes the request and reserves the next invocation.
func (l *Launch) BeginReplacement(request ReplacementRequest, id InvocationID, kind agentkind.Kind) (StartRequest, error) {
	if !request.Valid() || request.owner != l {
		return StartRequest{}, ErrRunChanged
	}
	*request.used = true
	a, ok := l.Agent(request.previous.Member.Name)
	if !ok || a.Ref != request.previous {
		return StartRequest{}, ErrRunChanged
	}
	return l.stage(a.Ref.Member.Name, id, kind, a.Ref.ID, ConversationSelection{})
}

// Stage assigns the invocation ID for a member without a registered agent.
func (l *Launch) Stage(label string, id InvocationID, kind agentkind.Kind, resume ConversationSelection) (StartRequest, error) {
	return l.stage(label, id, kind, "", resume)
}

// StageHire registers the hire and its first invocation together.
func (l *Launch) StageHire(hire Hire, id InvocationID, kind agentkind.Kind) error {
	if hire.Ref() == (HireRef{}) || id == "" {
		return ErrRunChanged
	}
	if _, exists := l.HiredWorker(hire.Name); exists {
		return ErrRunChanged
	}
	if _, err := l.Stage(hire.Name, id, kind, ConversationSelection{}); err != nil {
		return err
	}
	l.Hire(hire)
	return nil
}

// CancelHire cancels the first invocation and its matching hire before placement.
func (l *Launch) CancelHire(hire HireRef, id InvocationID) error {
	member := l.Member(hire.Name)
	if hire == (HireRef{}) || member.Hire != hire {
		return ErrRunChanged
	}
	if err := l.Cancel(StartRequest{Member: member, ID: id}, Invocation{}); err != nil {
		return err
	}
	l.RemoveHire(hire.Name)
	return nil
}

// StageAfterPaneLoss starts a fresh invocation for the same participation after
// a terminal read confirms that its exact registered pane has disappeared.
func (l *Launch) StageAfterPaneLoss(previous AgentRef, observed PaneClose, id InvocationID, kind agentkind.Kind) (StartRequest, error) {
	label := previous.Member.Name
	if observed.Result != Closed || observed.Pane != previous.Pane || previous.ID == "" ||
		id == "" || id == previous.ID || l.registration.Replacements[label].Request != "" {
		return StartRequest{}, ErrRunChanged
	}
	if _, current := l.CurrentAgent(previous); !current {
		return StartRequest{}, ErrRunChanged
	}
	// Apply has already observed the previous pane's absence. Retain its
	// registration until placement succeeds so cancel can restore it.
	l.rememberReplacement(label, id, Replaced)
	return l.stageRequest(label, id, kind, ConversationSelection{}), nil
}

func (l *Launch) stage(label string, id InvocationID, kind agentkind.Kind, previous InvocationID, resume ConversationSelection) (StartRequest, error) {
	current := l.registration.Invocations[label]
	if current.ID != previous || previous != "" && current.Pane == "" ||
		l.registration.Watcher.Label == label && l.registration.Watcher.Ref != "" {
		return StartRequest{}, ErrRunChanged
	}
	if previous != "" {
		if l.registration.Replacements[label].Request != "" {
			return StartRequest{}, ErrRunChanged
		}
		l.rememberReplacement(label, id, ReplacingPane)
	}
	return l.stageRequest(label, id, kind, resume), nil
}

func (l *Launch) rememberReplacement(label string, id InvocationID, stage ReplacementStage) {
	if l.registration.Replacements == nil {
		l.registration.Replacements = make(map[string]Replacement)
	}
	l.registration.Replacements[label] = Replacement{Previous: l.registration.Invocations[label], Request: id, Stage: stage}
}

func (l *Launch) stageRequest(label string, id InvocationID, kind agentkind.Kind, resume ConversationSelection) StartRequest {
	if l.registration.Invocations == nil {
		l.registration.Invocations = make(map[string]Invocation)
	}
	l.registration.Invocations[label] = Invocation{ID: id, Label: label, Kind: kind, Conversation: Conversation{Selected: resume}}
	return StartRequest{Member: l.Member(label), ID: id, Kind: kind, Resume: resume}
}

// Place binds the requested invocation to its actual window and pane.
func (l *Launch) Place(request StartRequest, window string, pane PaneRef, resumeHint ConversationRef) error {
	label := request.Member.Name
	current := l.registration.Invocations[label]
	if request.Member != l.Member(label) || current.ID == "" || current.ID != request.ID {
		return ErrRunChanged
	}
	current.Window, current.Pane = window, pane
	if current.Conversation.SeenPane != "" && current.Conversation.SeenPane != pane {
		current.Conversation = Conversation{Selected: current.Conversation.Selected}
	}
	if request.Resume.Ref != "" {
		current.Conversation.Selected = request.Resume
	}
	if current.Conversation.ResumeHint == "" {
		current.Conversation.ResumeHint = resumeHint
	}
	l.registration.Invocations[label] = current
	if pane != "" {
		exchange := l.registration.Replacements[label]
		if exchange.Stage != ReplacingPane {
			l.discardPreviousUnconfirmedSystem(label, request.ID)
		}
		if exchange.Request == request.ID && exchange.Stage == Replaced {
			delete(l.registration.Replacements, label)
		}
	}
	return nil
}

// Cancel removes a failed request and restores the previous agent if there was one.
func (l *Launch) Cancel(request StartRequest, previous Invocation) error {
	label := request.Member.Name
	current := l.registration.Invocations[label]
	if request.Member != l.Member(label) || current.ID == "" || current.ID != request.ID || current.Pane != "" {
		return ErrRunChanged
	}
	if saved, ok := l.registration.Replacements[label]; ok {
		if saved.Request != request.ID {
			return ErrRunChanged
		}
		if saved.Stage != Replaced || previous.ID != "" {
			if saved.Previous.ID != previous.ID || saved.Previous.Pane != previous.Pane {
				return ErrRunChanged
			}
		}
		previous = saved.Previous
	}
	if previous.ID == "" {
		delete(l.registration.Invocations, label)
	} else {
		if previous.Label != label || previous.Pane == "" {
			return ErrRunChanged
		}
		l.registration.Invocations[label] = previous
	}
	delete(l.registration.Replacements, label)
	return nil
}

// RollBack restores the original agent when the new pane closed. Otherwise
// the new registration keeps the old pane for cleanup.
func (l *Launch) RollBack(replacement, previous Invocation, oldClose, newClose PaneCloseResult) (ReplacementResult, error) {
	if newClose != Closed {
		ref := AgentRef{Member: l.Member(replacement.Label), ID: replacement.ID, Pane: replacement.Pane}
		return l.ReplacementClosed(ref, oldClose)
	}
	current := l.registration.Invocations[replacement.Label]
	if current.ID == "" || current.ID != replacement.ID || current.Pane != replacement.Pane ||
		previous.ID == "" || previous.Pane == "" || previous.Label != replacement.Label {
		return ReplacementResult{}, ErrRunChanged
	}
	if saved, ok := l.registration.Replacements[replacement.Label]; ok {
		if saved.Request != replacement.ID || saved.Previous.ID != previous.ID || saved.Previous.Pane != previous.Pane {
			return ReplacementResult{}, ErrRunChanged
		}
		previous = saved.Previous
	}
	l.registration.Invocations[previous.Label] = previous
	delete(l.registration.Replacements, replacement.Label)
	return ReplacementResult{}, nil
}

// ReplacementClosed settles an exchange or retains its old pane for down.
func (l *Launch) ReplacementClosed(ref AgentRef, oldClose PaneCloseResult) (ReplacementResult, error) {
	label := ref.Member.Name
	agent, ok := l.Agent(label)
	exchange := l.registration.Replacements[label]
	if !ok || agent.Ref != ref {
		return ReplacementResult{}, ErrRunChanged
	}
	// An old watcher can drop the exchange after the new pane was placed.
	// In that case do not fabricate the old pane.
	if exchange.Request == "" {
		return ReplacementResult{}, nil
	}
	if exchange.Request != ref.ID {
		return ReplacementResult{}, ErrRunChanged
	}
	l.discardPreviousUnconfirmedSystem(label, ref.ID)
	if oldClose == Closed {
		exchange.Stage = Replaced
		delete(l.registration.Replacements, label)
	} else {
		exchange.Stage = CleanupPending
		l.registration.Replacements[label] = exchange
	}
	return ReplacementResult{exchange, ref}, nil
}

// ReportConversation accepts the addressed invocation's native conversation report.
func (l *Launch) ReportConversation(ref AgentRef, source agentkind.Kind, conversation ConversationRef) (bool, error) {
	current := l.registration.Invocations[ref.Member.Name]
	if ref.Member != l.Member(ref.Member.Name) || current.ID == "" || current.ID != ref.ID ||
		current.Kind != source || current.Pane != "" && current.Pane != ref.Pane {
		return false, ErrRunChanged
	}
	if conversation == "" {
		return false, nil
	}
	changed := current.Conversation.Reported != conversation || current.Conversation.SeenPane != ref.Pane
	current.Conversation.Reported, current.Conversation.SeenPane = conversation, ref.Pane
	l.registration.Invocations[ref.Member.Name] = current
	return changed, nil
}
