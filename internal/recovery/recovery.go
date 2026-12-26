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

// Outcome records how the member returned after the server restarted.
type Outcome string

// Settled outcomes distinguish Rex restoring an agent from Staffing replacing it.
const (
	Restored  Outcome = "restored"
	Recovered Outcome = "recovered"
)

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
		r.needsHelp(req, NeedsPersonReason(NoConversation), check.Ref(), nil)
		return false
	case !check.Stored():
		r.needsHelp(req, NeedsPersonReason(MissingConversation), check.Ref(), alternatives)
		return false
	default:
		return true
	}
}

// RecordRestart saves the conversation and time of a claimed replacement.
func (r *Record) RecordRestart(member string, conversation staffing.ConversationRef) {
	p, found := r.Members[member]
	if !found {
		return
	}
	state, ok := p.State.(RestartingPhase)
	if !ok {
		return
	}
	state.Conversation = conversation
	p.State = state
	r.Members[member] = p
	r.Restarts = append(r.Restarts, Restart{Member: member, Conversation: conversation, At: state.Since, Try: p.Try})
}

func (r *Record) cancelRestart(agent staffing.AgentRef, offer liveOffer) {
	state := offer.state
	state.Rest, state.Reason = nil, WaitingReason(RecentInput)
	member := agent.Member.Name
	r.Members[member] = Phase{Agent: agent, Attempts: offer.attempts, State: state}
	if n := len(r.Restarts); n > 0 && r.Restarts[n-1].Member == member {
		r.Restarts = r.Restarts[:n-1]
	}
}

func (r *Record) needsHelp(req Request, reason NeedsPersonReason, conversation staffing.ConversationRef, alternatives []string) {
	p, found := r.Members[req.Member()]
	if !found {
		return
	}
	cause := ConversationUnavailable{Reason: reason, Conversation: conversation, Alternatives: alternatives}
	switch state := p.State.(type) {
	case CheckingPhase:
		cause.ObservedSince = state.Since
	case WaitingPhase:
		cause.ObservedSince = state.Since
	case RestartingPhase:
		cause.Claim = &FailedClaim{Previous: state.Previous, At: state.Since}
	case SettledPhase, EndedPhase, NeedsPersonPhase, UnknownPhase:
		return
	}
	p.State = NeedsPersonPhase{Cause: cause}
	r.Members[req.Member()] = p
}

// RestartInProgress reports whether a replacement still awaits status.
func (r Record) RestartInProgress() bool {
	for _, p := range r.Members {
		if _, restarting := p.State.(RestartingPhase); restarting {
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
	pane replacementPane
	key  offerKey
	live *liveOffer
}

type liveOffer struct {
	state    WaitingPhase
	attempts Attempts
}

func newOffer(phase Phase) *Request {
	offer := &Request{key: phase.offerKey()}
	if state, live := phase.State.(WaitingPhase); live {
		offer.live = &liveOffer{state: state, attempts: phase.Attempts}
	}
	return offer
}

// Member identifies the registration label addressed by the offer.
func (r Request) Member() string { return r.key.agent.Member.Name }

// Agent identifies the placed invocation addressed by the offer.
func (r Request) Agent() staffing.AgentRef { return r.key.agent }

// NeedsLivePane tells the reader when a detailed observation might advance recovery.
func (r Record) NeedsLivePane(launch staffing.LaunchRef, instance ServerInstance, observed Observation) bool {
	phase, found := r.Members[observed.Member()]
	return r.Instance != "" && r.Generation == launch && observed.Presence == Live && observed.Report == NoReport &&
		(r.Instance != instance || found && phase.ObservesLive())
}

// Step updates recovery from observations of every registered member in the generation, including members with unavailable panes.
// It offers at most one restart. Begin claims the offer under the machine lock.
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
	r.removeUnregisteredMembers(observed)
	var next *Request
	active := false
	for _, member := range observed {
		phase, found := r.Members[member.Member()]
		if !found || r.previousParticipation(phase, member.Agent) {
			phase = Phase{State: SettledPhase{}, Attempts: Attempts{KnowsReportsMissed: true}}
		}
		if phase.Agent.ID != "" && phase.Agent != member.Agent {
			phase = phase.forgetProcess()
		}
		if _, ended := phase.State.(EndedPhase); replaced && !ended {
			phase = Phase{State: CheckingPhase{Since: now}, Agent: member.Agent, Attempts: Attempts{KnowsReportsMissed: true}}
		}
		phase = advance(phase, member, now)
		restart, restarting := phase.State.(RestartingPhase)
		if !restarting || phase.Agent.ID == "" && restart.Previous == member.Agent.ID {
			phase.Agent = member.Agent
		}
		r.Members[member.Member()] = phase
		active = active || restarting
		if next == nil && eligible(phase, member, now) {
			next = newOffer(phase)
		}
	}
	if active {
		return nil
	}
	return next
}

func (r *Record) removeUnregisteredMembers(observed []Observation) {
	registered := make(map[string]bool, len(observed))
	for _, o := range observed {
		registered[o.Member()] = true
	}
	for label := range r.Members {
		if !registered[label] {
			delete(r.Members, label)
		}
	}
}

// A legacy row has only a label. A hire that started after the server change
// cannot inherit such a row without a matching invocation on the claim.
func (r Record) previousParticipation(phase Phase, agent staffing.AgentRef) bool {
	if phase.Agent.Member != (staffing.MemberRef{}) {
		return phase.Agent.Member != agent.Member
	}
	if r.Since.IsZero() || !agent.Member.Hire.At.After(r.Since) {
		return false
	}

	// A label-only legacy row can identify a later hire through an existing claim.
	var previous staffing.InvocationID
	switch state := phase.State.(type) {
	case RestartingPhase:
		previous = state.Previous
	case NeedsPersonPhase:
		if cause, ok := state.Cause.(ConversationUnavailable); ok && cause.Claim != nil {
			previous = cause.Claim.Previous
		}
	case SettledPhase, EndedPhase, CheckingPhase, WaitingPhase, UnknownPhase:
	}
	return previous == "" || previous != agent.ID
}

func eligible(p Phase, o Observation, now time.Time) bool {
	if o.Agent.ID == "" || o.Busy {
		return false
	}
	switch s := p.State.(type) {
	case WaitingPhase:
		return o.Presence == Live && Reason(s.Reason) == Resting && s.Rest != nil && s.Rest.reachedGrace(now) &&
			(p.Try == 0 || !now.Before(s.Since.Add(ShellGrace)))
	case CheckingPhase:
		return (o.Presence == Shell || o.Presence == Exited) && !now.Before(s.Since.Add(ShellGrace))
	case SettledPhase, EndedPhase, RestartingPhase, NeedsPersonPhase, UnknownPhase:
	}
	return false
}

type offerKey struct {
	state offerStateKey
	try   int
	agent staffing.AgentRef
}

type offerStateKey interface{ offerStateKey() }

type checkingOfferKey struct {
	since  time.Time
	pid    int
	reason WaitingReason
}

type waitingOfferKey struct {
	since        time.Time
	pid          int
	reason       WaitingReason
	restingSince time.Time
}

func (checkingOfferKey) offerStateKey() {}
func (waitingOfferKey) offerStateKey()  {}

func (p Phase) offerKey() offerKey {
	key := offerKey{try: p.Try, agent: p.Agent}
	switch s := p.State.(type) {
	case CheckingPhase:
		key.state = checkingOfferKey{since: s.Since, pid: s.Unreadable.PID, reason: s.Unreadable.Reason}
	case WaitingPhase:
		waiting := waitingOfferKey{since: s.Since, pid: s.PID, reason: s.Reason}
		if s.Rest != nil {
			waiting.restingSince = s.Rest.Since
		}
		key.state = waiting
	case SettledPhase, EndedPhase, RestartingPhase, NeedsPersonPhase, UnknownPhase:
	}
	return key
}

// Begin claims a request after the watcher has acquired the restart lock.
func (r *Record) Begin(req Request, now time.Time) bool {
	current, found := r.Members[req.Member()]
	if !found || req.Agent().ID == "" || current.offerKey() != req.key || r.RestartInProgress() {
		return false
	}
	current.Try++
	current.State = RestartingPhase{Since: now, Previous: req.Agent().ID}
	r.Members[req.Member()] = current
	return true
}

// Retry records a failed start without waiting out its report deadline.
func (r *Record) Retry(member string, now time.Time) {
	p, found := r.Members[member]
	if !found {
		return
	}
	if _, restarting := p.State.(RestartingPhase); restarting {
		r.Members[member] = retry(p, now)
	}
}

func retry(p Phase, now time.Time) Phase {
	if p.Try >= MaxTries {
		p.State = NeedsPersonPhase{Cause: AttemptsExhaustedCause{}}
	} else {
		p.State = CheckingPhase{Since: now.Add(time.Minute << max(0, p.Try-1)).Add(-ShellGrace)}
	}
	return p
}

func advance(p Phase, o Observation, now time.Time) Phase {
	if s, ok := p.State.(RestartingPhase); ok {
		return advanceRestarting(p, s, o, now)
	}
	if o.Report == ReadyReport {
		state, _ := p.State.(SettledPhase)
		switch p.State.(type) {
		case CheckingPhase, WaitingPhase, NeedsPersonPhase:
			if p.Agent.ID != "" && p.Agent == o.Agent {
				state.Outcome = Restored
			}
		case SettledPhase, EndedPhase, RestartingPhase, UnknownPhase:
		}
		return Phase{State: SettledPhase{Outcome: state.Outcome}}
	}
	switch s := p.State.(type) {
	case SettledPhase:
		return advanceSettled(p, s, o, now)
	case CheckingPhase:
		return advanceChecking(p, s.Since, s.Unreadable, o, now)
	case WaitingPhase:
		return advanceChecking(p, s.Since, s.LiveReading, o, now)
	case NeedsPersonPhase:
		cause, observes := s.Cause.(ObservationUnavailable)
		if observes && o.Presence == Live && o.On != NoClassifier {
			return advanceChecking(p, cause.Since, cause.Reading, o, now)
		}
		if observes && cause.unreadable() && o.Presence != Unavailable {
			p.State = CheckingPhase{Since: cause.Since, Unreadable: cause.Reading}
			return advanceChecking(p, cause.Since, cause.Reading, o, now)
		}
	case EndedPhase, RestartingPhase, UnknownPhase:
	}
	return p
}

func advanceRestarting(p Phase, s RestartingPhase, o Observation, now time.Time) Phase {
	if o.Report == ReadyReport && o.Agent.ID != "" && o.Agent.ID != s.Previous &&
		(s.AwaitingReport.ID == "" || o.Agent == s.AwaitingReport) {
		if s.AwaitingReport.ID != "" {
			return Phase{State: SettledPhase{Outcome: Recovered}}
		}
		return Phase{State: SettledPhase{}}
	}
	if now.Before(s.Since.Add(ReportGrace)) {
		return p
	}
	if s.AwaitingReport.ID != "" {
		p.ReportsMissed++
	}
	return retry(p, now)
}

func advanceSettled(p Phase, s SettledPhase, o Observation, now time.Time) Phase {
	if o.Presence != Exited {
		return Phase{State: SettledPhase{Outcome: s.Outcome}}
	}
	if s.ExitSeen.IsZero() {
		s.ExitSeen = now
	}
	if !now.Before(s.ExitSeen.Add(EndGrace)) {
		return Phase{State: EndedPhase{}}
	}
	p.State = s
	return p
}

func advanceChecking(p Phase, since time.Time, reading LiveReading, o Observation, now time.Time) Phase {
	if o.Report == PermissionReport {
		p.State = WaitingPhase{Since: since, LiveReading: LiveReading{Reason: WaitingReason(Question)}}
		return p
	}
	switch o.Presence {
	case Shell, Exited:
		p.State = CheckingPhase{Since: since}
		return p
	case Live:
		return advanceLive(p, since, reading, o, now)
	default:
		if !now.Before(since.Add(ReportGrace)) {
			p.State = unavailablePhase(since, LiveReading{Reason: WaitingReason(NoObservation)})
			return p
		}
		reading.UnclearSince = time.Time{}
		switch s := p.State.(type) {
		case CheckingPhase:
			s.Unreadable = reading
			p.State = s
		case WaitingPhase:
			s.LiveReading, s.Rest = reading, nil
			p.State = s
		case SettledPhase, EndedPhase, RestartingPhase, NeedsPersonPhase, UnknownPhase:
		}
		return p
	}
}

func unavailablePhase(since time.Time, reading LiveReading) NeedsPersonPhase {
	return NeedsPersonPhase{Cause: ObservationUnavailable{Since: since, Reading: reading}}
}

func advanceLive(p Phase, since time.Time, reading LiveReading, o Observation, now time.Time) Phase {
	if o.On == NoClassifier {
		if !now.Before(since.Add(ReportGrace)) {
			p.State = unavailablePhase(since, LiveReading{Reason: WaitingReason(CannotTellIdle)})
		} else if s, ok := p.State.(WaitingPhase); ok {
			s.Rest = nil
			p.State = s
		}
		return p
	}
	if o.On == CannotTellIdle || o.On == NoObservation {
		return advanceUnclear(p, since, reading, o, now)
	}
	next := WaitingPhase{Since: since, LiveReading: LiveReading{Reason: WaitingReason(o.On), PID: o.PID}}
	if o.On == Resting {
		previous, _ := p.State.(WaitingPhase)
		rest := previous.Rest
		start := now
		if rest != nil && !rest.Since.IsZero() && o.PID == previous.PID &&
			(rest.ProcessStarted.IsZero() || o.Started.Equal(rest.ProcessStarted)) &&
			!o.Started.After(rest.Since) {
			start = rest.Since
		}
		next.Rest = &RestInterval{Since: start, ProcessStarted: o.Started}
		if !TerminalQuiet(o.LastInput, now) {
			next.Reason = WaitingReason(RecentInput)
		}
	}
	p.State = next
	return p
}

func advanceUnclear(p Phase, since time.Time, reading LiveReading, o Observation, now time.Time) Phase {
	if Reason(reading.Reason) != o.On || reading.PID != o.PID || reading.UnclearSince.IsZero() {
		reading = LiveReading{Reason: WaitingReason(o.On), PID: o.PID, UnclearSince: now}
	}
	if !now.Before(reading.UnclearSince.Add(ReportGrace)) {
		p.State = unavailablePhase(since, reading)
	} else {
		p.State = WaitingPhase{Since: since, LiveReading: reading}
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
			switch state := phase.State.(type) {
			case WaitingPhase:
				if state.Rest != nil {
					rest := *state.Rest
					state.Rest = &rest
					phase.State = state
				}
			case NeedsPersonPhase:
				if cause, ok := state.Cause.(ConversationUnavailable); ok {
					cause.Alternatives = slices.Clone(cause.Alternatives)
					if cause.Claim != nil {
						claim := *cause.Claim
						cause.Claim = &claim
					}
					phase.State = NeedsPersonPhase{Cause: cause}
				}
			case SettledPhase, EndedPhase, CheckingPhase, RestartingPhase, UnknownPhase:
			}
			snapshot.Members[member] = phase
		}
	}
	snapshot.Restarts = slices.Clone(r.Restarts)
	return snapshot
}
