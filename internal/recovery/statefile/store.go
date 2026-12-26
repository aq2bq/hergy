// Package statefile persists Recovery facts and projects the original keys.
package statefile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
	atomicfile "github.com/aq2bq/hergy/internal/statefile"
)

type legacyRecord struct {
	Generation staffing.LaunchRef     `json:"generation"`
	Instance   string                 `json:"instance_id"`
	Since      time.Time              `json:"since,omitzero"`
	Members    map[string]phaseFields `json:"members"`
	Restarts   []restart              `json:"restarts,omitempty"`
}

type phaseFields struct {
	Kind         string                   `json:"phase"`
	RestingSince time.Time                `json:"resting_since,omitzero"`
	UnclearSince time.Time                `json:"unclear_since,omitzero"`
	PID          int                      `json:"pid,omitempty"`
	Since        time.Time                `json:"since,omitzero"`
	Try          int                      `json:"try,omitempty"`
	On           string                   `json:"reason,omitempty"`
	Previous     staffing.InvocationID    `json:"previous_attempt,omitempty"`
	Session      staffing.ConversationRef `json:"session,omitempty"`
	Alternatives []string                 `json:"alternatives,omitempty"`
}

type restart struct {
	Member  string                   `json:"member"`
	Session staffing.ConversationRef `json:"session"`
	At      time.Time                `json:"at"`
	Try     int                      `json:"try"`
}

func (r restart) restore() recovery.Restart {
	return recovery.Restart{Member: r.Member, Conversation: r.Session, At: r.At, Try: r.Try}
}

func projectRestart(r recovery.Restart) restart {
	return restart{Member: r.Member, Session: r.Conversation, At: r.At, Try: r.Try}
}

const version = 1

type model struct {
	Version  int                   `json:"version"`
	Launch   staffing.LaunchRef    `json:"launch"`
	Instance string                `json:"server_instance"`
	Since    time.Time             `json:"epoch_since,omitzero"`
	Members  map[string]savedPhase `json:"members"`
	Restarts []restart             `json:"restarts,omitempty"`
}

type savedPhase struct {
	ProcessStarted time.Time `json:"process_started,omitzero"`
	phaseFields
	Agent          agentRef `json:"registered_invocation,omitzero"`
	AwaitingReport agentRef `json:"awaiting_report,omitzero"`
	ReportsMissed  *int     `json:"attempts_without_report,omitempty"`
	Outcome        string   `json:"outcome,omitempty"`
}

type agentRef struct {
	Launch staffing.LaunchRef    `json:"launch"`
	Member string                `json:"member"`
	Hire   string                `json:"hire,omitempty"`
	Hired  time.Time             `json:"hired_at,omitzero"`
	ID     staffing.InvocationID `json:"id,omitempty"`
	Pane   staffing.PaneRef      `json:"pane,omitempty"`
}

func savedAgent(ref staffing.AgentRef) agentRef {
	return agentRef{Launch: ref.Member.Launch, Member: ref.Member.Name,
		Hire: ref.Member.Hire.Name, Hired: ref.Member.Hire.At, ID: ref.ID, Pane: ref.Pane}
}

func (a agentRef) restore() staffing.AgentRef {
	return staffing.AgentRef{
		Member: staffing.MemberRef{Launch: a.Launch, Name: a.Member, Hire: staffing.HireRef{Name: a.Hire, At: a.Hired.UTC()}},
		ID:     a.ID, Pane: a.Pane,
	}
}

// Path is the per-team instance recovery record in hergy's state directory.
func Path(dir, teamInstance string) string {
	return filepath.Join(dir, "recovery", teamInstance+".json")
}

// Load reads a whole recovery record or initializes an empty one.
func Load(path string, record *recovery.Record) error {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		*record = recovery.Record{}
		return nil
	}
	if err != nil {
		return err
	}
	*record, err = Read(raw)
	return err
}

// Read uses only the model when its key is present.
func Read(raw []byte) (recovery.Record, error) {
	var outer struct {
		Model json.RawMessage `json:"recovery_model"`
	}
	if err := json.Unmarshal(raw, &outer); err != nil {
		return recovery.Record{}, err
	}
	if outer.Model == nil {
		var old legacyRecord
		if err := json.Unmarshal(raw, &old); err != nil {
			return recovery.Record{}, err
		}
		return importLegacy(old), nil
	}
	return readModel(outer.Model)
}

func readModel(raw []byte) (recovery.Record, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return recovery.Record{}, errors.New("recovery_model is null")
	}
	var saved model
	if err := json.Unmarshal(raw, &saved); err != nil {
		return recovery.Record{}, err
	}
	if saved.Version != version {
		return recovery.Record{}, fmt.Errorf("unsupported recovery_model version %d", saved.Version)
	}
	record := recovery.Record{Generation: saved.Launch, Instance: recovery.ServerInstance(saved.Instance), Since: saved.Since,
		Restarts: convert(saved.Restarts, restart.restore)}
	if saved.Members != nil {
		record.Members = make(map[string]recovery.Phase, len(saved.Members))
	}
	for label, member := range saved.Members {
		phase := member.restore(recovery.PhaseHistory{
			Outcome: readOutcome(member.Outcome), AwaitingReport: member.AwaitingReport.restore(),
		})
		phase.Agent = member.Agent.restore()
		phase.ProcessStarted = member.ProcessStarted
		if member.ReportsMissed != nil {
			phase.KnowsReportsMissed, phase.ReportsMissed = true, *member.ReportsMissed
		}
		record.Members[label] = phase
	}
	return record, nil
}

// importLegacy is the sole fallback for older writers. A label and an old
// invocation ID do not provide a pane, hire, or replacement result.
func importLegacy(old legacyRecord) recovery.Record {
	record := recovery.Record{Generation: old.Generation, Instance: recovery.ServerInstance(old.Instance), Since: old.Since,
		Restarts: convert(old.Restarts, restart.restore)}
	if old.Members != nil {
		record.Members = make(map[string]recovery.Phase, len(old.Members))
	}
	for label, member := range old.Members {
		record.Members[label] = member.restore(recovery.PhaseHistory{})
	}
	return record
}

func (p phaseFields) restore(history recovery.PhaseHistory) recovery.Phase {
	state, history := readPhaseState(p.Kind, history)
	return recovery.Phase{
		State: state, History: history, RestingIntervalInference: recovery.RestingIntervalInference{RestingSince: p.RestingSince, PID: p.PID},
		UnclearSince: p.UnclearSince, Since: p.Since, Try: p.Try, On: readPhaseReason(p.On), Previous: p.Previous,
		Conversation: p.Session, Alternatives: p.Alternatives,
	}
}

func projectPhase(p recovery.Phase) phaseFields {
	return phaseFields{Kind: savePhaseState(p.State), RestingSince: p.RestingSince, PID: p.PID, UnclearSince: p.UnclearSince,
		Since: p.Since, Try: p.Try, On: savePhaseReason(p.On), Previous: p.Previous, Session: p.Conversation, Alternatives: p.Alternatives}
}

func projectModelPhase(p recovery.Phase, fields phaseFields) savedPhase {
	history := p.History
	if state, ok := p.State.(recovery.SettledPhase); ok {
		history.Outcome = state.Outcome
	}
	if state, ok := p.State.(recovery.RestartingPhase); ok {
		history.AwaitingReport = state.AwaitingReport
	}
	member := savedPhase{phaseFields: fields, ProcessStarted: p.ProcessStarted, Agent: savedAgent(p.Agent),
		AwaitingReport: savedAgent(history.AwaitingReport), Outcome: saveOutcome(history.Outcome)}
	if p.KnowsReportsMissed {
		member.ReportsMissed = &p.ReportsMissed
	}
	return member
}

func convert[T, U any](values []T, f func(T) U) []U {
	if values == nil {
		return nil
	}
	result := make([]U, len(values))
	for i, value := range values {
		result[i] = f(value)
	}
	return result
}

// Save publishes the projected legacy keys and model in one atomic rename.
func Save(path string, record recovery.Record) error {
	out := struct {
		legacyRecord
		Model model `json:"recovery_model"`
	}{
		legacyRecord: legacyRecord{Generation: record.Generation, Instance: string(record.Instance), Since: record.Since,
			Restarts: convert(record.Restarts, projectRestart)},
		Model: model{Version: version, Launch: record.Generation, Instance: string(record.Instance), Since: record.Since},
	}
	out.Model.Restarts = out.Restarts
	if record.Members != nil {
		out.Members = make(map[string]phaseFields, len(record.Members))
		out.Model.Members = make(map[string]savedPhase, len(record.Members))
	}
	for label, phase := range record.Members {
		fields := projectPhase(phase)
		out.Members[label] = fields
		out.Model.Members[label] = projectModelPhase(phase, fields)
	}
	raw, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return atomicfile.Write(path, ".recovery-*", append(raw, '\n'))
}

// Clear removes the record when the team instance stops.
func Clear(dir, teamInstance string) error {
	err := os.Remove(Path(dir, teamInstance))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
