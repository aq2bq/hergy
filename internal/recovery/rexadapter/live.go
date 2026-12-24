package rexadapter

import (
	"slices"

	"github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
)

// LivePaneReader reads the conversation and details for a live registered pane.
type LivePaneReader interface {
	RecoverySession(staffing.AgentRef) (staffing.ConversationRef, error)
	ReadLiveRecoveryPane(name.PaneID, staffing.MemberStart, string) (recovery.PaneObservation, error)
}

// ObserveLive adds detailed pane observations when Recovery needs them. A
// failed detailed read stays unknown, with any observed process ID retained.
func ObserveLive(reader LivePaneReader, record recovery.Record, launch *staffing.Launch, instance recovery.ServerInstance,
	observations []recovery.Observation, startFor func(string) (staffing.MemberStart, bool)) ([]recovery.Observation, map[string]recovery.PaneObservation) {
	observations = slices.Clone(observations)
	var seen map[string]recovery.PaneObservation
	for i := range observations {
		o := &observations[i]
		if !record.NeedsLivePane(launch.Ref(), instance, *o) {
			continue
		}
		a, found := launch.Agent(o.Member())
		if !found || !agentcli.Lookup(a.Kind).LiveRecovery().Supported() {
			continue
		}
		o.On = recovery.NoObservation
		start, found := startFor(o.Member())
		if !found || start.Kind != a.Kind {
			continue
		}
		session, err := reader.RecoverySession(a.Ref)
		if err != nil || session == "" {
			continue
		}
		pane, err := reader.ReadLiveRecoveryPane(name.PaneID(a.Ref.Pane), start, string(session))
		o.PID = pane.PID
		if err != nil {
			continue
		}
		seen = o.AddLivePane(pane, seen)
	}
	return observations, seen
}
