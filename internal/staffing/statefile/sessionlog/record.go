package sessionlog

import (
	"slices"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter"
)

// Recorder applies one operation's run identity, clock, and storage error
// reporting. Begin can allocate the run after the recorder is set up.
type Recorder struct {
	Log    Log
	Run    func() Run
	Now    func() time.Time
	Report func(error)
}

// Begin records the creation of the team instance's tab, even if its agents fail to start.
func (r Recorder) Begin(starts ...staffing.MemberStart) {
	refs := make(map[string]SessionID)
	for _, start := range starts {
		if resume := start.Resume; resume != nil {
			refs[start.Name.String()] = SessionID{Agent: start.Kind.String(), Kind: resume.SessionKind, Value: resume.SessionValue}
		}
	}
	r.save(r.Run(), Record{Phase: Began, PlannedResume: refs})
}

// Booted marks a resumed team instance's completed boot.
func (r Recorder) Booted(starts []staffing.MemberStart) {
	if slices.ContainsFunc(starts, func(s staffing.MemberStart) bool { return s.Resume != nil }) {
		r.save(r.Run(), Record{Phase: Booted})
	}
}

// Starting marks the pane before Agent can replace its agent. Start records
// the outcome under the same request time.
func (r Recorder) Starting(start *staffing.MemberStart, pane domainname.PaneID, requestedAt time.Time) {
	record := startRecord(start, pane, requestedAt)
	record.Phase = Starting
	r.save(r.Run(), record)
}

// Start records a launch attempt and reads its session only after bootstrap receipt.
func (r Recorder) Start(h rexadapter.Sessions, start *staffing.MemberStart, pane domainname.PaneID, requestedAt time.Time, reason Reason) {
	run := r.Run()
	if run.Generation.String() == "" {
		return
	}
	record := startRecord(start, pane, requestedAt)
	record.Phase, record.Reason = Started, reason
	if reason == NoReason {
		record.Reference, record.Reason = observe(h, record)
	} else if agent, err := h.RetainedSession(pane); err == nil {
		record.Reference, _ = referenceFrom(agent, record)
	}
	r.save(run, record)
}

func startRecord(start *staffing.MemberStart, pane domainname.PaneID, requestedAt time.Time) Record {
	record := Record{Name: start.Short.String(), Agent: start.Name.String(), Pane: pane,
		Worker: start.From.String() != "", Kind: start.Kind.String(), RequestedAt: &requestedAt}
	if resume := start.Resume; resume != nil {
		record.ResumeReference = &SessionID{Agent: start.Kind.String(), Kind: resume.SessionKind, Value: resume.SessionValue}
	}
	return record
}

// BeforeClose records the observation while the agent is still available. The
// returned function cancels that boundary if Agent refuses the close.
func (r Recorder) BeforeClose(h rexadapter.Sessions, name domainname.Seen, pane domainname.PaneID, worker bool) func() {
	run := r.Run()
	if run.Generation.String() == "" {
		return nil
	}
	previous, ok := r.find(run, name, pane, worker)
	if !ok {
		return nil
	}
	next := previous
	next.Phase = Closing
	next.Reference, next.Reason = observe(h, next)
	r.save(run, next)
	return func() {
		previous.Phase = CloseFailed
		previous.Reference, previous.Reason = nil, NoReason
		r.save(run, previous)
	}
}

// ReplyConversation reads the ID for the live agent's reply. When Rex has not
// reported an ID of the right kind, the selected conversation on this exact
// pane is the available evidence.
func (r *Recorder) ReplyConversation(agent rexadapter.Agent, worker bool) staffing.ConversationRef {
	_, kind, ref, id := agent.Session.Parts()
	if r == nil {
		return staffing.ConversationRef(id)
	}
	reported := staffing.ConversationKey{Agent: kind, Kind: ref, Value: id}
	if reply := staffing.ChooseReplyConversation(agent.Kind, reported, staffing.ConversationKey{}); reply != "" {
		return reply
	}
	record, found := r.find(r.Run(), agent.Name, agent.PaneID, worker)
	if !found || !record.matchesAgent(agent) || record.ResumeReference == nil {
		return ""
	}
	return staffing.ChooseReplyConversation(agent.Kind, reported, staffing.ConversationKey(*record.ResumeReference))
}

func (r Recorder) find(run Run, name domainname.Seen, pane domainname.PaneID, worker bool) (Record, bool) {
	records, err := r.Log.Read(run.Instance)
	if err != nil {
		r.Report(err)
		return Record{}, false
	}
	for _, record := range slices.Backward(records) {
		if record.Phase == Started && record.Generation == run.Generation.String() && record.Agent == name.String() && record.Worker == worker {
			return record, record.Pane == pane && record.Reason != StartFailed
		}
	}
	return Record{}, false
}

func (r Recorder) save(run Run, record Record) {
	if run.Generation.String() == "" {
		return
	}
	record.Instance = run.Instance.String()
	record.Generation = run.Generation.String()
	record.Project = run.Project.String()
	record.At = r.Now()
	if err := r.Log.append(run.Instance, record); err != nil {
		r.Report(err)
	}
}

func observe(h rexadapter.Sessions, record Record) (*reference, Reason) {
	agent, err := h.RetainedSession(record.Pane)
	switch {
	case rexadapter.Is(err, rexadapter.Gone):
		return nil, AgentGone
	case err != nil:
		return nil, AgentReadError
	}
	observed := record.withSession(agent)
	return observed.Reference, observed.Reason
}

// withSession validates a live agent's reference against the recorded identity
// and returns the observation without writing it to the log.
func (r Record) withSession(agent rexadapter.Agent) Record {
	r.Reference, r.Reason = referenceFrom(agent, r)
	return r
}

// ConfirmsLiveAttempt matches the recorded pane, member and agent kind in
// the launch's observed team instance or worker tab.
func (r Record) ConfirmsLiveAttempt(teamInstance domainname.InstanceName, tabs []rexadapter.Tab, agents []rexadapter.Agent) bool {
	if r.Pane == "" {
		return false
	}
	label := teamInstance.String()
	if r.Worker {
		worker, err := domainname.ParseWorkerName(r.Name)
		if err != nil {
			return false
		}
		label = teamInstance.WorkerTab(worker).String()
	}
	tabID := ""
	for _, tab := range tabs {
		if tab.Label.String() == label {
			if tabID != "" {
				return false
			}
			tabID = tab.ID
		}
	}
	return tabID != "" && slices.ContainsFunc(agents, func(agent rexadapter.Agent) bool {
		return agent.TabID == tabID && r.matchesAgent(agent)
	})
}

// matchesAgent reports whether this record and the agent name the same pane,
// agent name and kind.
func (r Record) matchesAgent(agent rexadapter.Agent) bool {
	return r.Pane != "" && agent.PaneID == r.Pane && agent.Name.String() == r.Agent && agent.Kind.String() == r.Kind
}

func referenceFrom(agent rexadapter.Agent, record Record) (*reference, Reason) {
	if !record.matchesAgent(agent) {
		return nil, AgentGone
	}
	source, kind, idKind, value := agent.Session.Parts()
	if value == "" {
		return nil, Missing
	}
	if source == "" || kind != record.Kind || idKind == "" || strings.TrimSpace(value) == "" {
		return nil, InvalidReference
	}
	return &reference{Source: source, Agent: kind, Kind: idKind, Value: value}, NoReason
}
