// Package recovery decides when a Rex run needs repair from its observations.
package recovery

import (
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

// Kind describes a member's recovery phase.
type Kind string

// Recovery phases.
const (
	Settled     Kind = "settled"
	Ended       Kind = "ended"
	Checking    Kind = "checking"
	Waiting     Kind = "waiting"
	Restarting  Kind = "restarting"
	NeedsPerson Kind = "needs-person"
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

// Phase records one member's current recovery state.
type Phase struct {
	Outcome Outcome
	Kind    Kind
	RestingIntervalInference
	UnclearSince       time.Time
	Since              time.Time
	Try                int
	On                 Reason
	Previous           staffing.InvocationID
	Conversation       staffing.ConversationRef
	Alternatives       []string
	Agent              staffing.AgentRef
	AwaitingReport     staffing.AgentRef
	ReportsMissed      int
	KnowsReportsMissed bool
}

// ObservesLive reports whether another screen observation can advance the phase.
func (p Phase) ObservesLive() bool {
	return p.Kind == Checking || p.Kind == Waiting ||
		p.Kind == NeedsPerson && (p.On == CannotTellIdle || p.On == NoObservation)
}

// ServerInstance identifies the observed Rex server between restarts.
type ServerInstance string

// Record holds one team's observations for the current run generation.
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
	p.Kind, p.On, p.Conversation, p.Alternatives = NeedsPerson, reason, conversation, alternatives
	r.Members[req.Member()] = p
}

// RestartInProgress reports whether a replacement still awaits status.
func (r Record) RestartInProgress() bool {
	for _, p := range r.Members {
		if p.Kind == Restarting {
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
	if generation == "" || instance == "" {
		return nil
	}
	if r.Generation != generation || r.Instance == "" {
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
		if phase.Kind == "" {
			phase = Phase{Kind: Settled, KnowsReportsMissed: true}
		}
		if replaced && phase.Kind != Ended {
			phase = Phase{Kind: Checking, Since: now, Agent: member.Agent, KnowsReportsMissed: true}
		}
		phase = advance(phase, member, now)
		if phase.Kind != Restarting || phase.Agent.ID == "" && phase.Previous == member.Agent.ID {
			phase.Agent = member.Agent
		}
		r.Members[member.Member()] = phase
		active = active || phase.Kind == Restarting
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
		return p.Kind == Waiting && p.On == Resting && p.reachedGrace(now) &&
			(p.Try == 0 || !now.Before(p.Since.Add(ShellGrace)))
	}
	return p.Kind == Checking && (o.Presence == Shell || o.Presence == Exited) && !now.Before(p.Since.Add(ShellGrace))
}

// Begin claims a request after the watcher has acquired the restart lock.
func (r *Record) Begin(req Request, now time.Time) bool {
	current := r.Members[req.Member()]
	if req.agent.ID == "" || current.Kind != req.phase.Kind || current.Since != req.phase.Since || current.Try != req.phase.Try ||
		current.RestingSince != req.phase.RestingSince || current.PID != req.phase.PID || current.On != req.phase.On || current.Agent != req.agent {
		return false
	}
	for _, phase := range r.Members {
		if phase.Kind == Restarting {
			return false
		}
	}
	r.Members[req.Member()] = Phase{Kind: Restarting, Try: current.Try + 1, Since: now, Previous: req.agent.ID, Agent: req.agent,
		ReportsMissed: current.ReportsMissed, KnowsReportsMissed: current.KnowsReportsMissed}
	return true
}

// Retry records a failed start without waiting out its report deadline.
func (r *Record) Retry(member string, now time.Time) {
	if p := r.Members[member]; p.Kind == Restarting {
		r.Members[member] = retry(p, now)
	}
}

func retry(p Phase, now time.Time) Phase {
	next := Phase{Agent: p.Agent, Try: p.Try, ReportsMissed: p.ReportsMissed, KnowsReportsMissed: p.KnowsReportsMissed}
	if p.Try >= MaxTries {
		next.Kind, next.On = NeedsPerson, AttemptsExhausted
		return next
	}
	next.Kind, next.Since = Checking, now.Add(time.Minute<<max(0, p.Try-1)).Add(-ShellGrace)
	return next
}

func advance(p Phase, o Observation, now time.Time) Phase {
	if p.Kind == Restarting {
		if o.Report == ReadyReport && o.Agent.ID != "" && o.Agent.ID != p.Previous &&
			(p.AwaitingReport.ID == "" || o.Agent == p.AwaitingReport) {
			if p.AwaitingReport.ID != "" {
				return Phase{Kind: Settled, Outcome: Recovered}
			}
			return Phase{Kind: Settled}
		}
		if now.Before(p.Since.Add(ReportGrace)) {
			return p
		}
		if p.AwaitingReport.ID != "" {
			p.ReportsMissed++
		}
		return retry(p, now)
	}
	if o.Report == ReadyReport {
		if (p.Kind == Checking || p.Kind == Waiting || p.Kind == NeedsPerson) && p.Agent.ID != "" && p.Agent == o.Agent {
			return Phase{Kind: Settled, Outcome: Restored}
		}
		return Phase{Kind: Settled, Outcome: p.Outcome}
	}
	switch p.Kind {
	case Settled, Ended:
		return advanceSettled(p, o, now)
	case Checking, Waiting:
		return advanceChecking(p, o, now)
	case NeedsPerson:
		if o.Presence == Live && o.On != NoClassifier && p.ObservesLive() {
			return advanceChecking(p, o, now)
		}
		if p.On == NoObservation && o.Presence != Unavailable {
			p.Kind = Checking
			return advanceChecking(p, o, now)
		}
		return p
	default:
		return p
	}
}

func advanceSettled(p Phase, o Observation, now time.Time) Phase {
	if p.Kind == Ended {
		return p
	}
	if o.Presence != Exited {
		return Phase{Kind: Settled, Outcome: p.Outcome}
	}
	if p.Since.IsZero() {
		p.Since = now
	}
	if !now.Before(p.Since.Add(EndGrace)) {
		return Phase{Kind: Ended}
	}
	return p
}

func advanceChecking(p Phase, o Observation, now time.Time) Phase {
	if o.Report == PermissionReport {
		return p.await(Waiting, Question)
	}
	switch o.Presence {
	case Shell, Exited:
		return p.await(Checking, NoClassifier)
	case Live:
		return advanceLive(p, o, now)
	default:
		if !now.Before(p.Since.Add(ReportGrace)) {
			return p.await(NeedsPerson, NoObservation)
		}
		p.UnclearSince = time.Time{}
		p.breakRest()
		return p
	}
}

func (p Phase) await(kind Kind, reason Reason) Phase {
	return Phase{Kind: kind, On: reason, Since: p.Since, Try: p.Try, Agent: p.Agent,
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
		return p.await(NeedsPerson, CannotTellIdle)
	}
	if o.On == CannotTellIdle || o.On == NoObservation {
		return advanceUnclear(p, o, now)
	}
	p.Kind, p.On, p.UnclearSince = Waiting, o.On, time.Time{}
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
	p.Kind, p.On, p.PID = Waiting, o.On, o.PID
	if !now.Before(p.UnclearSince.Add(ReportGrace)) {
		p.Kind = NeedsPerson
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

// Pending reports whether delivery should hold this member's messages.
func (r Record) Pending(generation staffing.LaunchRef, instance ServerInstance, member string) bool {
	if generation != r.Generation || r.Instance == "" || instance == "" {
		return false
	}
	phase := r.Members[member]
	return phase.Kind != Ended && (r.Instance != instance || (phase.Kind != "" && phase.Kind != Settled))
}
