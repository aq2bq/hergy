// Package staffing owns a running team's registration and invocation decisions.
package staffing

import (
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
)

type LaunchRef string
type InvocationID string
type PaneRef string
type ConversationRef string

// HireRef is the identity on the worker's saved hire row. An agent replacement
// does not change the row. UTC normalization removes clock and location data.
type HireRef struct {
	Name string
	At   time.Time
}

type MemberRef struct {
	Launch LaunchRef
	Name   string
	Hire   HireRef
}

type AgentRef struct {
	Member MemberRef
	ID     InvocationID
	Pane   PaneRef
}

type Workspace struct {
	ID, Label string
}

type WorkerSlot struct {
	From, Purpose, Profile, Start, Env string
}

type Hire struct {
	Name, From, Purpose, Tab string
	Time                     time.Time
}

func (h Hire) Ref() HireRef {
	if h.Name == "" || h.Time.IsZero() {
		return HireRef{}
	}
	return HireRef{Name: h.Name, At: h.Time.UTC()}
}

type RuleText struct {
	Path, Layer, Text string
}

// Receipt is a confirmed prompt in the current registration. Old receipts
// have no invocation field, so the member's prompt remains a separate fact.
type Receipt struct {
	Name, Short, Prompt, Command string
	Time                         time.Time
	Docs                         []RuleText
	Start, Env, Executable, Lang string
}

type Topology struct {
	Base, Edited string
}

type LaunchPlace struct {
	Project, Layer, TeamYAML string
	Workspace                Workspace
}

// Registration is the detached set of facts used when restoring a Launch.
type Registration struct {
	Ref              LaunchRef
	Team, Definition string
	Place            LaunchPlace
	StartedAt        time.Time
	Executable, Lang string
	Reserved         bool
	Topology         *Topology
	WorkerSlots      []WorkerSlot
	Hires            []Hire
	Received         []Receipt
	Invocations      map[string]Invocation
	Replacements     map[string]Replacement
	Startup          StartupResult
	Bootstrap        []PromptOutcome
}

type Launch struct{ registration Registration }

func Restore(reg Registration) *Launch { return &Launch{registration: reg.clone()} }

func (l *Launch) Ref() LaunchRef { return l.registration.Ref }
func (l *Launch) Team() string   { return l.registration.Team }

func (l *Launch) Registration() Registration { return l.registration.clone() }

func (r Registration) clone() Registration {
	r.WorkerSlots = slices.Clone(r.WorkerSlots)
	r.Hires = slices.Clone(r.Hires)
	r.Received = slices.Clone(r.Received)
	for i := range r.Received {
		r.Received[i].Docs = slices.Clone(r.Received[i].Docs)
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

func (l *Launch) Publish() { l.registration.Reserved = false }

func (l *Launch) SetTopology(topology *Topology) { l.registration.Topology = topology }

// PromptOperation distinguishes a new pane, a new process and a resend.
type PromptOperation uint8

const (
	ReceivedInNewPane PromptOperation = iota
	ReceivedAfterRestart
	ReceivedAgain
)

func (l *Launch) Receive(receipts []Receipt, operation PromptOperation) {
	for _, receipt := range receipts {
		index := slices.IndexFunc(l.registration.Received, func(member Receipt) bool { return member.Name == receipt.Name })
		var previous Receipt
		if index >= 0 {
			previous = l.registration.Received[index]
		}
		if operation != ReceivedInNewPane {
			receipt.Env = previous.Env
		}
		if operation == ReceivedAgain {
			receipt.Start = previous.Start
		}
		receipt.Docs = slices.Clone(receipt.Docs)
		if index >= 0 {
			l.registration.Received[index] = receipt
		} else {
			l.registration.Received = append(l.registration.Received, receipt)
		}
	}
}

func (l *Launch) Hire(worker Hire) {
	index := slices.IndexFunc(l.registration.Hires, func(current Hire) bool { return current.Name == worker.Name })
	if index < 0 {
		l.registration.Hires = append(l.registration.Hires, worker)
		return
	}
	l.registration.Hires[index] = worker
}

func (l *Launch) RemoveHire(name string) {
	l.registration.Hires = slices.DeleteFunc(l.registration.Hires, func(worker Hire) bool { return worker.Name == name })
	delete(l.registration.Invocations, name)
	delete(l.registration.Replacements, name)
}

func (l *Launch) Member(name string) MemberRef {
	for _, worker := range l.registration.Hires {
		if worker.Name == name {
			return MemberRef{Launch: l.Ref(), Name: name, Hire: worker.Ref()}
		}
	}
	return MemberRef{Launch: l.Ref(), Name: name}
}

type ConversationSelection struct{ Ref ConversationRef }

type ConversationStorage uint8

const (
	ConversationUnknown ConversationStorage = iota
	ConversationStored
	ConversationMissing
	ConversationReadFailed
)

type ConversationCheck struct {
	ref     ConversationRef
	storage ConversationStorage
}

func CheckConversation(ref ConversationRef, storage ConversationStorage) ConversationCheck {
	return ConversationCheck{ref: ref, storage: storage}
}

func (c ConversationCheck) Ref() ConversationRef         { return c.ref }
func (c ConversationCheck) Storage() ConversationStorage { return c.storage }
func (c ConversationCheck) Stored() bool                 { return c.ref != "" && c.storage == ConversationStored }

type Conversation struct {
	Selected   ConversationSelection
	Reported   ConversationRef
	SeenPane   PaneRef
	ResumeHint ConversationRef // the session written to the terminal resume record at placement
}

func (c Conversation) Active() ConversationRef {
	if c.Reported != "" {
		return c.Reported
	}
	return c.Selected.Ref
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

func (l *Launch) Agent(name string) (Agent, bool) {
	i, ok := l.registration.Invocations[name]
	if !ok || i.Pane == "" {
		return Agent{}, false
	}
	return Agent{AgentRef{l.Member(name), i.ID, i.Pane}, i.Kind, i.Conversation}, true
}

var ErrRunChanged = errors.New("team run changed")

// Replacement stages describe a single exchange of invocations.
type ReplacementStage uint8

const (
	ReplacingPane ReplacementStage = iota + 1
	CleanupPending
	Replaced
)

type Replacement struct {
	Previous Invocation
	Request  InvocationID
	Stage    ReplacementStage
}

type ReplacementResult struct {
	replacement Replacement
	current     AgentRef
}

func (r ReplacementResult) Valid() bool              { return r.replacement.Request != "" }
func (r ReplacementResult) Replacement() Replacement { return r.replacement }
func (r ReplacementResult) Current() AgentRef        { return r.current }

func (l *Launch) Invocation(label string) (Invocation, bool) {
	i, ok := l.registration.Invocations[label]
	return i, ok
}

type ReplacementRequest struct {
	owner    *Launch
	previous AgentRef
	used     *bool
}

func (r ReplacementRequest) Valid() bool { return r.owner != nil && r.used != nil && !*r.used }

func (l *Launch) RequestReplacement(previous AgentRef) (ReplacementRequest, bool) {
	a, ok := l.Agent(previous.Member.Name)
	if !ok || a.Ref != previous || l.registration.Replacements[previous.Member.Name].Stage == CleanupPending {
		return ReplacementRequest{}, false
	}
	return ReplacementRequest{owner: l, previous: previous, used: new(bool)}, true
}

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

func (l *Launch) Stage(label string, id InvocationID, kind agentkind.Kind, resume ConversationSelection) (StartRequest, error) {
	return l.stage(label, id, kind, "", resume)
}

func (l *Launch) stage(label string, id InvocationID, kind agentkind.Kind, previous InvocationID, resume ConversationSelection) (StartRequest, error) {
	current := l.registration.Invocations[label]
	if current.ID != previous || previous != "" && current.Pane == "" {
		return StartRequest{}, ErrRunChanged
	}
	if previous != "" {
		if l.registration.Replacements[label].Stage == CleanupPending {
			return StartRequest{}, ErrRunChanged
		}
		if l.registration.Replacements == nil {
			l.registration.Replacements = make(map[string]Replacement)
		}
		l.registration.Replacements[label] = Replacement{Previous: current, Request: id, Stage: ReplacingPane}
	}
	if l.registration.Invocations == nil {
		l.registration.Invocations = make(map[string]Invocation)
	}
	l.registration.Invocations[label] = Invocation{ID: id, Label: label, Kind: kind, Conversation: Conversation{Selected: resume}}
	return StartRequest{Member: l.Member(label), ID: id, Kind: kind, Resume: resume}, nil
}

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
	return nil
}

func (l *Launch) Cancel(request StartRequest, previous Invocation) error {
	label := request.Member.Name
	current := l.registration.Invocations[label]
	if request.Member != l.Member(label) || current.ID == "" || current.ID != request.ID || current.Pane != "" {
		return ErrRunChanged
	}
	if previous.ID == "" {
		delete(l.registration.Invocations, label)
	} else {
		l.registration.Invocations[label] = previous
	}
	delete(l.registration.Replacements, label)
	return nil
}

func (l *Launch) RollBack(replacement, previous Invocation) error {
	current := l.registration.Invocations[replacement.Label]
	if current.ID == "" || current.ID != replacement.ID || current.Pane != replacement.Pane ||
		previous.ID == "" || previous.Pane == "" || previous.Label != replacement.Label {
		return ErrRunChanged
	}
	if saved, ok := l.registration.Replacements[replacement.Label]; ok {
		if saved.Request != replacement.ID || saved.Previous.ID != previous.ID || saved.Previous.Pane != previous.Pane {
			return ErrRunChanged
		}
		previous = saved.Previous
	}
	l.registration.Invocations[previous.Label] = previous
	delete(l.registration.Replacements, replacement.Label)
	return nil
}

func (l *Launch) ReplacementClosed(ref AgentRef, oldClosed bool) (ReplacementResult, error) {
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
	if oldClosed {
		exchange.Stage = Replaced
		delete(l.registration.Replacements, label)
	} else {
		exchange.Stage = CleanupPending
		l.registration.Replacements[label] = exchange
	}
	return ReplacementResult{exchange, ref}, nil
}

func (l *Launch) ReportConversation(ref AgentRef, source string, conversation ConversationRef) (bool, error) {
	current := l.registration.Invocations[ref.Member.Name]
	if ref.Member != l.Member(ref.Member.Name) || current.ID == "" || current.ID != ref.ID ||
		current.Kind.String() != source || current.Pane != "" && current.Pane != ref.Pane {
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
