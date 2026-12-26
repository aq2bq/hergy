// Package recovery decides when a Rex run needs repair from its observations.
package recovery

import (
	"reflect"
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

// Recovery grace periods and the maximum number of attempts.
const (
	EndGrace      = 10 * time.Second
	ShellGrace    = 30 * time.Second
	ReportGrace   = time.Minute
	MaxTries      = 5
	RestingGrace  = 20 * time.Second
	QuietTerminal = 2 * time.Minute
)

// Reason identifies what keeps a member from settling.
//
//hergy:observation Record.ApproveReplacement ReplacementApproval.ConfirmPane for replacement authorization and final pane recheck
//hergy:observation ScreenFacts.BeforeTurnHistory ScreenFacts.AfterTurnHistory for screen classification and history reads
type Reason string

// Waiting and failure reasons.
const (
	NoClassifier        Reason = ""
	Resting             Reason = "resting"
	UnsentText          Reason = "draft"
	BackgroundTask      Reason = "background-task"
	TurnRunning         Reason = "turn"
	Question            Reason = "question"
	CannotTellIdle      Reason = "unknown"
	RecentInput         Reason = "recent-input"
	NoObservation       Reason = "no-observation"
	MissingConversation Reason = "missing-session"
	NoConversation      Reason = "no-session"
	AttemptsExhausted   Reason = "attempts-exhausted"
)

// RestingIntervalInference links consecutive resting observations of one process.
// Rex cannot report whether a process was resting between observations.
type RestingIntervalInference struct {
	ProcessStarted time.Time
	RestingSince   time.Time
	PID            int
}

func (r RestingIntervalInference) reachedGrace(now time.Time) bool {
	return !r.RestingSince.IsZero() && !now.Before(r.RestingSince.Add(RestingGrace))
}

// Outcome records how the member returned after the server restarted.
type Outcome string

// Settled outcomes distinguish Rex restoring an agent from Staffing replacing it.
const (
	Restored  Outcome = "restored"
	Recovered Outcome = "recovered"
)

// PhaseState identifies the current phase and holds the data specific to it.
//
//sumtype:decl
type PhaseState interface{ recoveryPhase() }

// SettledPhase is an invocation requiring no replacement.
type SettledPhase struct{ Outcome Outcome }

func (SettledPhase) recoveryPhase() {}

// EndedPhase is an invocation that is no longer taking part.
type EndedPhase struct{}

func (EndedPhase) recoveryPhase() {}

// CheckingPhase waits for enough observations to make a decision.
type CheckingPhase struct{}

func (CheckingPhase) recoveryPhase() {}

// WaitingPhase waits for an observed condition to change.
type WaitingPhase struct{}

func (WaitingPhase) recoveryPhase() {}

// RestartingPhase is a claimed replacement awaiting its ready report.
type RestartingPhase struct{ AwaitingReport staffing.AgentRef }

func (RestartingPhase) recoveryPhase() {}

// NeedsPersonPhase is a recovery stopped for a person's decision.
type NeedsPersonPhase struct{}

func (NeedsPersonPhase) recoveryPhase() {}

// UnknownPhase preserves an unrecognized saved phase.
type UnknownPhase struct{ Name string }

func (UnknownPhase) recoveryPhase() {}

// PhaseHistory preserves report facts retained from another phase.
type PhaseHistory struct {
	Outcome        Outcome
	AwaitingReport staffing.AgentRef
}

// Phase records the current phase and observations retained between phases.
type Phase struct {
	State   PhaseState
	History PhaseHistory
	RestingIntervalInference
	UnclearSince       time.Time
	Since              time.Time
	Try                int
	On                 Reason
	Previous           staffing.InvocationID
	Conversation       staffing.ConversationRef
	Alternatives       []string
	Agent              staffing.AgentRef
	ReportsMissed      int
	KnowsReportsMissed bool
}

func inPhase[T PhaseState](p Phase) bool {
	_, ok := p.State.(T)
	return ok
}

func samePhaseState(left, right PhaseState) bool {
	if unknown, ok := left.(UnknownPhase); ok {
		other, ok := right.(UnknownPhase)
		return ok && unknown == other
	}
	return reflect.TypeOf(left) == reflect.TypeOf(right)
}

func (p Phase) outcome() Outcome {
	if state, ok := p.State.(SettledPhase); ok {
		return state.Outcome
	}
	return p.History.Outcome
}

func (p Phase) awaitingReport() staffing.AgentRef {
	if state, ok := p.State.(RestartingPhase); ok {
		return state.AwaitingReport
	}
	return p.History.AwaitingReport
}

// enter changes the phase without discarding observations from the previous one.
func (p *Phase) enter(state PhaseState) {
	p.History = PhaseHistory{Outcome: p.outcome(), AwaitingReport: p.awaitingReport()}
	p.State = state
}

// ObservesLive reports whether another screen observation can advance the phase.
func (p Phase) ObservesLive() bool {
	return inPhase[CheckingPhase](p) || inPhase[WaitingPhase](p) ||
		inPhase[NeedsPersonPhase](p) && (p.On == CannotTellIdle || p.On == NoObservation)
}

// ServerInstance identifies the observed Rex server between restarts.
type ServerInstance string

// Record holds one team instance's observations for the current run generation.
type Record struct {
	Generation  staffing.LaunchRef
	Instance    ServerInstance
	Since       time.Time
	Members     map[string]Phase
	Restarts    []Restart
	shellChecks map[staffing.AgentRef]shellCheck
}

// Restart records which conversation a replacement attempted to resume.
type Restart struct {
	Member       string
	Conversation staffing.ConversationRef
	At           time.Time
	Try          int
}

// PrepareConversation requires a known conversation, a driver that can resume
// it, and a positive storage observation. Alternatives are for the human.
func (r *Record) PrepareConversation(req Request, canResume bool, check staffing.ConversationCheck, alternatives []string) bool {
	switch {
	case !canResume || check.Ref() == "":
		r.needsHelp(req, NoConversation, check.Ref(), nil)
		return false
	case !check.Stored():
		r.needsHelp(req, MissingConversation, check.Ref(), alternatives)
		return false
	default:
		return true
	}
}

// RecordRestart saves the conversation and time of a claimed replacement.
func (r *Record) RecordRestart(member string, conversation staffing.ConversationRef) {
	p := r.Members[member]
	p.Conversation = conversation
	r.Members[member] = p
	r.Restarts = append(r.Restarts, Restart{Member: member, Conversation: conversation, At: p.Since, Try: p.Try})
}

func (r *Record) cancelRestart(req Request) {
	p := req.phase
	p.RestingIntervalInference, p.On = RestingIntervalInference{}, RecentInput
	r.Members[req.Member()] = p
	if n := len(r.Restarts); n > 0 && r.Restarts[n-1].Member == req.Member() {
		r.Restarts = r.Restarts[:n-1]
	}
}

func (r *Record) needsHelp(req Request, reason Reason, conversation staffing.ConversationRef, alternatives []string) {
	p := r.Members[req.Member()]
	p.enter(NeedsPersonPhase{})
	p.On, p.Conversation, p.Alternatives = reason, conversation, alternatives
	r.Members[req.Member()] = p
}

// RestartInProgress reports whether a replacement still awaits status.
func (r Record) RestartInProgress() bool {
	for _, p := range r.Members {
		if inPhase[RestartingPhase](p) {
			return true
		}
	}
	return false
}

// Presence describes the process seen in a registered pane.
//
//hergy:observation Record.ApproveReplacement ReplacementApproval.ConfirmPane for replacement authorization and final pane recheck
//hergy:observation Presence.NeedsShellCheck PaneObservation.NeedsLiveReplacementRecheck for requesting pane observations
//hergy:observation Observation.WitnessedExit for interpreting exit evidence
type Presence uint8

// Process observations.
const (
	Unavailable Presence = iota
	Exited
	// Shell is a foreground shell with no child process.
	Shell
	Live
)

// Report describes a member's readiness to resume its current conversation.
type Report uint8

// Reports distinguish silence, readiness, permission and a report that did
// not establish readiness.
const (
	NoReport Report = iota
	ReadyReport
	PermissionReport
	UnreadyReport
)

// Observation supplies the process and readiness report for one member.
type Observation struct {
	Agent     staffing.AgentRef
	Presence  Presence
	Busy      bool
	LastInput time.Time
	PID       int
	Started   time.Time
	Report    Report
	On        Reason
}

// Member returns the label of the observed registration.
func (o Observation) Member() string { return o.Agent.Member.Name }

// Request is eligible to run only while the phase that produced it still holds.
type Request struct {
	pane  replacementPane
	agent staffing.AgentRef
	phase Phase
}

// Member identifies the registration label addressed by the offer.
func (r Request) Member() string { return r.agent.Member.Name }

// Agent identifies the placed invocation addressed by the offer.
func (r Request) Agent() staffing.AgentRef { return r.agent }

// NeedsLivePane tells the reader when a detailed observation might advance recovery.
func (r Record) NeedsLivePane(launch staffing.LaunchRef, instance ServerInstance, observed Observation) bool {
	return r.Instance != "" && r.Generation == launch && observed.Presence == Live && observed.Report == NoReport &&
		(r.Instance != instance || r.Members[observed.Member()].ObservesLive())
}

// Step updates the observed phases and offers at most one restart. Begin
// claims that request only once the caller has obtained the machine lock.
func (r *Record) Step(generation staffing.LaunchRef, instance ServerInstance, now time.Time, observed []Observation) *Request {
	if generation == "" || !r.CanReview(instance) {
		return nil
	}
	if !r.BelongsTo(generation) || r.Instance == "" {
		*r = Record{Generation: generation, Instance: instance}
	}
	if r.Members == nil {
		r.Members = make(map[string]Phase)
	}
	replaced := r.Instance != instance
	if replaced {
		r.Since = now
		clear(r.shellChecks)
	}
	r.Instance = instance
	r.breakUnobservedRest(observed)
	var next *Request
	active := false
	for _, member := range observed {
		phase := r.Members[member.Member()]
		if r.previousParticipation(phase, member.Agent) {
			phase = Phase{}
		}
		if phase.Agent.ID != "" && phase.Agent != member.Agent {
			phase.RestingIntervalInference = RestingIntervalInference{}
		}
		if phase.State == nil {
			phase = Phase{State: SettledPhase{}, KnowsReportsMissed: true}
		}
		if replaced && !inPhase[EndedPhase](phase) {
			phase = Phase{State: CheckingPhase{}, Since: now, Agent: member.Agent, KnowsReportsMissed: true}
		}
		phase = advance(phase, member, now)
		if !inPhase[RestartingPhase](phase) || phase.Agent.ID == "" && phase.Previous == member.Agent.ID {
			phase.Agent = member.Agent
		}
		r.Members[member.Member()] = phase
		active = active || inPhase[RestartingPhase](phase)
		if next == nil && eligible(phase, member, now) {
			next = &Request{agent: member.Agent, phase: phase}
		}
	}
	if active {
		return nil
	}
	return next
}

func (r *Record) breakUnobservedRest(observed []Observation) {
	for label, phase := range r.Members {
		if !phase.RestingSince.IsZero() && !slices.ContainsFunc(observed, func(o Observation) bool { return o.Member() == label }) {
			phase.breakRest()
			r.Members[label] = phase
		}
	}
}

// A legacy row has only a label. A hire that started after the server change
// cannot inherit such a row without a matching invocation on the claim.
func (r Record) previousParticipation(phase Phase, agent staffing.AgentRef) bool {
	if phase.Agent.Member != (staffing.MemberRef{}) {
		return phase.Agent.Member != agent.Member
	}
	return !r.Since.IsZero() && agent.Member.Hire.At.After(r.Since) &&
		(phase.Previous == "" || phase.Previous != agent.ID)
}

func eligible(p Phase, o Observation, now time.Time) bool {
	if o.Agent.ID == "" || o.Busy {
		return false
	}
	if o.Presence == Live {
		return inPhase[WaitingPhase](p) && p.On == Resting && p.reachedGrace(now) &&
			(p.Try == 0 || !now.Before(p.Since.Add(ShellGrace)))
	}
	return inPhase[CheckingPhase](p) && (o.Presence == Shell || o.Presence == Exited) && !now.Before(p.Since.Add(ShellGrace))
}

// Begin claims a request after the watcher has acquired the restart lock.
func (r *Record) Begin(req Request, now time.Time) bool {
	current := r.Members[req.Member()]
	if req.agent.ID == "" || !samePhaseState(current.State, req.phase.State) || current.Since != req.phase.Since || current.Try != req.phase.Try ||
		current.RestingSince != req.phase.RestingSince || current.PID != req.phase.PID || current.On != req.phase.On || current.Agent != req.agent {
		return false
	}
	for _, phase := range r.Members {
		if inPhase[RestartingPhase](phase) {
			return false
		}
	}
	r.Members[req.Member()] = Phase{State: RestartingPhase{}, Try: current.Try + 1, Since: now, Previous: req.agent.ID, Agent: req.agent,
		ReportsMissed: current.ReportsMissed, KnowsReportsMissed: current.KnowsReportsMissed}
	return true
}

// Retry records a failed start without waiting out its report deadline.
func (r *Record) Retry(member string, now time.Time) {
	if p := r.Members[member]; inPhase[RestartingPhase](p) {
		r.Members[member] = retry(p, now)
	}
}

func retry(p Phase, now time.Time) Phase {
	next := Phase{Agent: p.Agent, Try: p.Try, ReportsMissed: p.ReportsMissed, KnowsReportsMissed: p.KnowsReportsMissed}
	if p.Try >= MaxTries {
		next.State, next.On = NeedsPersonPhase{}, AttemptsExhausted
		return next
	}
	next.State, next.Since = CheckingPhase{}, now.Add(time.Minute<<max(0, p.Try-1)).Add(-ShellGrace)
	return next
}

func advance(p Phase, o Observation, now time.Time) Phase {
	if restart, ok := p.State.(RestartingPhase); ok {
		if o.Report == ReadyReport && o.Agent.ID != "" && o.Agent.ID != p.Previous &&
			(restart.AwaitingReport.ID == "" || o.Agent == restart.AwaitingReport) {
			if restart.AwaitingReport.ID != "" {
				return Phase{State: SettledPhase{Outcome: Recovered}}
			}
			return Phase{State: SettledPhase{}}
		}
		if now.Before(p.Since.Add(ReportGrace)) {
			return p
		}
		if restart.AwaitingReport.ID != "" {
			p.ReportsMissed++
		}
		return retry(p, now)
	}
	if o.Report == ReadyReport {
		if (inPhase[CheckingPhase](p) || inPhase[WaitingPhase](p) || inPhase[NeedsPersonPhase](p)) && p.Agent.ID != "" && p.Agent == o.Agent {
			return Phase{State: SettledPhase{Outcome: Restored}}
		}
		return Phase{State: SettledPhase{Outcome: p.outcome()}}
	}
	switch p.State.(type) {
	case SettledPhase, EndedPhase:
		return advanceSettled(p, o, now)
	case CheckingPhase, WaitingPhase:
		return advanceChecking(p, o, now)
	case NeedsPersonPhase:
		if o.Presence == Live && o.On != NoClassifier && p.ObservesLive() {
			return advanceChecking(p, o, now)
		}
		if p.On == NoObservation && o.Presence != Unavailable {
			p.enter(CheckingPhase{})
			return advanceChecking(p, o, now)
		}
		return p
	case RestartingPhase, UnknownPhase, nil:
	}
	return p
}

func advanceSettled(p Phase, o Observation, now time.Time) Phase {
	if inPhase[EndedPhase](p) {
		return p
	}
	if o.Presence != Exited {
		return Phase{State: SettledPhase{Outcome: p.outcome()}}
	}
	if p.Since.IsZero() {
		p.Since = now
	}
	if !now.Before(p.Since.Add(EndGrace)) {
		return Phase{State: EndedPhase{}}
	}
	return p
}

func advanceChecking(p Phase, o Observation, now time.Time) Phase {
	if o.Report == PermissionReport {
		return p.await(WaitingPhase{}, Question)
	}
	switch o.Presence {
	case Shell, Exited:
		return p.await(CheckingPhase{}, NoClassifier)
	case Live:
		return advanceLive(p, o, now)
	default:
		if !now.Before(p.Since.Add(ReportGrace)) {
			return p.await(NeedsPersonPhase{}, NoObservation)
		}
		p.UnclearSince = time.Time{}
		p.breakRest()
		return p
	}
}

func (p Phase) await(state PhaseState, reason Reason) Phase {
	return Phase{State: state, On: reason, Since: p.Since, Try: p.Try, Agent: p.Agent,
		ReportsMissed: p.ReportsMissed, KnowsReportsMissed: p.KnowsReportsMissed}
}

func (p *Phase) breakRest() {
	p.RestingSince, p.ProcessStarted = time.Time{}, time.Time{}
}

func advanceLive(p Phase, o Observation, now time.Time) Phase {
	if o.On == NoClassifier {
		p.breakRest()
		if now.Before(p.Since.Add(ReportGrace)) {
			return p
		}
		return p.await(NeedsPersonPhase{}, CannotTellIdle)
	}
	if o.On == CannotTellIdle || o.On == NoObservation {
		return advanceUnclear(p, o, now)
	}
	p.enter(WaitingPhase{})
	p.On, p.UnclearSince = o.On, time.Time{}
	if o.On != Resting {
		p.breakRest()
		p.PID = o.PID
		return p
	}
	if p.RestingSince.IsZero() || o.PID != p.PID ||
		!p.ProcessStarted.IsZero() && !o.Started.Equal(p.ProcessStarted) ||
		o.Started.After(p.RestingSince) {
		p.RestingSince, p.PID = now, o.PID
	}
	p.ProcessStarted = o.Started
	if !TerminalQuiet(o.LastInput, now) {
		p.On = RecentInput
	}
	return p
}

func advanceUnclear(p Phase, o Observation, now time.Time) Phase {
	if p.On != o.On || p.PID != o.PID || p.UnclearSince.IsZero() {
		p.UnclearSince = now
	}
	p.breakRest()
	p.enter(WaitingPhase{})
	p.On, p.PID = o.On, o.PID
	if !now.Before(p.UnclearSince.Add(ReportGrace)) {
		p.enter(NeedsPersonPhase{})
	}
	return p
}

// TerminalQuiet reports whether the last known tty access is old enough for replacement.
func TerminalQuiet(last, now time.Time) bool {
	return terminalQuietFor(last, now, QuietTerminal)
}

func terminalQuietFor(last, now time.Time, grace time.Duration) bool {
	return !last.IsZero() && !now.Before(last.Add(grace))
}

// Snapshot copies the observations that are visible in status and storage.
func (r Record) Snapshot() Record {
	snapshot := r
	snapshot.shellChecks = nil
	if r.Members != nil {
		snapshot.Members = make(map[string]Phase, len(r.Members))
		for member, phase := range r.Members {
			phase.Alternatives = slices.Clone(phase.Alternatives)
			snapshot.Members[member] = phase
		}
	}
	snapshot.Restarts = slices.Clone(r.Restarts)
	return snapshot
}
