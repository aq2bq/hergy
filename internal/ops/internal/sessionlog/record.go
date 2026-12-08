package sessionlog

import (
	"slices"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/definition"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/ops/internal/herdr"
	"github.com/aq2bq/hergy/internal/ops/internal/protocol"
)

// Recorder applies one operation's run identity, clock, and storage error
// reporting. Begin can allocate the run after the recorder is set up.
type Recorder struct {
	Log    Log
	Run    func() Run
	Now    func() time.Time
	Report func(error)
}

// Begin records the creation of the team's tab, even if its agents fail to start.
func (r Recorder) Begin() {
	run := r.Run()
	r.save(run, Record{Phase: Began})
}

// Start records a launch attempt and reads its session only after bootstrap receipt.
func (r Recorder) Start(h *herdr.Herdr, start *definition.Start, pane domainname.PaneID, requestedAt time.Time, reason Reason) {
	run := r.Run()
	if run.Generation.String() == "" {
		return
	}
	record := Record{Phase: Started, Name: start.Short.String(), Herdr: start.Name.String(), Pane: pane,
		Worker: start.From.String() != "", Kind: start.Kind, RequestedAt: &requestedAt, Reason: reason}
	if reason == "" {
		record.Reference, record.Reason = observe(h, record)
	}
	r.save(run, record)
}

// BeforeClose records the observation while the agent is still available. The
// returned function cancels that boundary if Herdr refuses the close.
func (r Recorder) BeforeClose(h *herdr.Herdr, name domainname.Seen, pane domainname.PaneID, worker bool) func() {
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
		previous.Reference, previous.Reason = nil, ""
		r.save(run, previous)
	}
}

func (r Recorder) find(run Run, name domainname.Seen, pane domainname.PaneID, worker bool) (Record, bool) {
	records, err := r.Log.Read(run.Team)
	if err != nil {
		r.Report(err)
		return Record{}, false
	}
	for _, record := range slices.Backward(records) {
		if record.Phase == Started && record.Generation == run.Generation.String() && record.Herdr == name.String() && record.Worker == worker {
			return record, record.Pane == pane && record.Reason != StartFailed
		}
	}
	return Record{}, false
}

func (r Recorder) save(run Run, record Record) {
	if run.Generation.String() == "" {
		return
	}
	record.Team = run.Team.String()
	record.Generation = run.Generation.String()
	record.Project = run.Project.String()
	record.At = r.Now()
	if err := r.Log.append(run.Team, record); err != nil {
		r.Report(err)
	}
}

func observe(h *herdr.Herdr, record Record) (*reference, Reason) {
	agent, err := h.Agent(record.Pane)
	switch {
	case protocol.ErrorCode(err) == herdr.AgentNotFound:
		return nil, AgentGone
	case err != nil:
		return nil, HerdrError
	case agent.Name.String() != record.Herdr || agent.PaneID != record.Pane || agent.Kind != record.Kind:
		return nil, AgentGone
	}
	source, kind, idKind, value := agent.Session.Parts()
	if value == "" {
		if h.IntegrationOutdated(agent.Kind) {
			return nil, Outdated
		}
		return nil, Missing
	}
	if source == "" || kind != record.Kind || idKind == "" || strings.TrimSpace(value) == "" {
		return nil, InvalidReference
	}
	return &reference{Source: source, Agent: kind, Kind: idKind, Value: value}, ""
}
