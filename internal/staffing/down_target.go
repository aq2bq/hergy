package staffing

import (
	"maps"
	"slices"

	"github.com/aq2bq/hergy/internal/domain/name"
)

// DownRequest resolves a word against registered launches and hires.
type DownRequest string

// RegistrationLookup describes how a down request should use the first read.
type RegistrationLookup uint8

// Registration reads either finish selection, require another read, or use the available candidates.
const (
	DownUseCandidates RegistrationLookup = iota
	DownUseRegistration
	DownReadAll
)

// AfterRegistrationRead prefers an exact registration, even when its panes
// are absent. A missing exact registration may still name a worker elsewhere.
func (request DownRequest) AfterRegistrationRead(found bool) RegistrationLookup {
	if found {
		return DownUseRegistration
	}
	if _, err := name.ParseInstanceName(string(request)); err == nil {
		return DownReadAll
	}
	return DownUseCandidates
}

// DownWorkerName is the short and full name of a candidate belonging to a launch.
type DownWorkerName struct{ Instance, Short, Agent, Label name.Seen }

// DownSelection describes the selected target or why a request is ambiguous.
type DownSelection struct {
	Instance name.Seen
	Workers  []DownWorkerName
	Refusal  DownRefusal
}

// DownRefusal distinguishes the ways a down request can fail to select a target.
type DownRefusal uint8

// Outcomes of resolving a down name against the observed launch and hire names.
const (
	DownNoRefusal DownRefusal = iota
	DownNoTeam
	DownNeedTeam
	DownBoth
	DownAmbiguousWorker
	DownNotFound
)

// Select resolves the name after the registrations and their hires are read.
func (request DownRequest) Select(teamInstances []name.Seen, workers []DownWorkerName) DownSelection {
	if request == "" {
		switch len(teamInstances) {
		case 0:
			return DownSelection{Refusal: DownNoTeam}
		case 1:
			return DownSelection{Instance: teamInstances[0]}
		default:
			return DownSelection{Refusal: DownNeedTeam}
		}
	}
	var selection DownSelection
	for _, teamInstance := range teamInstances {
		if teamInstance.String() == string(request) {
			selection.Instance = teamInstance
			break
		}
	}
	for _, worker := range workers {
		if worker.Short.String() == string(request) || worker.Agent.String() == string(request) {
			selection.Workers = append(selection.Workers, worker)
		}
	}
	switch {
	case selection.Instance.String() != "" && len(selection.Workers) > 0:
		selection.Refusal = DownBoth
	case selection.Instance.String() != "" || len(selection.Workers) == 1:
	case len(selection.Workers) > 1:
		selection.Refusal = DownAmbiguousWorker
	default:
		selection.Refusal = DownNotFound
	}
	return selection
}

// InstanceDownState captures the observed named member panes for down reporting.
type InstanceDownState struct {
	Members, LiveMembers []name.Seen
}

// Stopped reports whether there is a member pane but no live member in the tab.
func (s InstanceDownState) Stopped() bool {
	return len(s.LiveMembers) == 0 && len(s.Members) > 0
}

// Roster gives down its reporting order. A stopped launch uses its named
// panes, and an unreadable template falls back to the observed live members.
func (s InstanceDownState) Roster(defined []name.Seen, templateReadable bool) ([]name.Seen, bool) {
	if s.Stopped() {
		return s.Members, true
	}
	if !templateReadable {
		return s.LiveMembers, false
	}
	return defined, false
}

// RegisteredDownCandidates adds registrations that were not seen as running.
func RegisteredDownCandidates(running []name.Seen, registered []*Launch) []int {
	known := make(map[string]bool, len(running))
	for _, teamInstance := range running {
		known[teamInstance.String()] = true
	}
	var additional []int
	for i, launch := range registered {
		if launch == nil || launch.Ref() == "" || known[launch.Name().String()] {
			continue
		}
		known[launch.Name().String()] = true
		additional = append(additional, i)
	}
	return additional
}

// MemberLabels lists named member panes for a preview, in template order
// followed by the remaining labels in name order.
func (s InstanceDownState) MemberLabels(teamInstance name.Seen, configured []MemberStart) []string {
	remaining := make(map[string]bool, len(s.Members))
	for _, pane := range s.Members {
		if pane.String() != teamInstance.Watcher().String() {
			remaining[name.ShortIn(pane, teamInstance).String()] = true
		}
	}
	var labels []string
	for _, member := range configured {
		short := member.Short.String()
		if remaining[short] {
			labels = append(labels, short)
			delete(remaining, short)
		}
	}
	return append(labels, slices.Sorted(maps.Keys(remaining))...)
}
