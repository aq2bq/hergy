package rexadapter

import (
	"iter"
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
)

// ObservePanes checks registered invocations and independently started
// watchers. The caller supplies one serialized Rex feed observation.
func (a ResumeAssessment) ObservePanes(source staffingrex.PaneObservations, launch *staffing.Launch,
	watchers iter.Seq2[rexid.Block, int]) []ResumeStatus {
	if launch == nil {
		return nil
	}
	var checks []ResumeStatus
	for _, invocation := range launch.Invocations() {
		if read, ok := a.registeredStatus(source, launch, invocation); ok {
			checks = append(checks, read)
		}
	}
	watcherLabel := launch.Name().Observation().Watcher().String()
	for block, pid := range watchers {
		if read, ok := a.watcherStatus(source, watcherLabel, block, pid); ok {
			checks = append(checks, read)
		}
	}
	slices.SortFunc(checks, func(a, b ResumeStatus) int { return strings.Compare(a.Label, b.Label) })
	return checks
}

func (a ResumeAssessment) registeredStatus(source staffingrex.PaneObservations, launch *staffing.Launch,
	invocation staffing.Invocation) (ResumeStatus, bool) {
	ref := staffing.AgentRef{Member: launch.Member(invocation.Label), ID: invocation.ID, Pane: invocation.Pane}
	workspace := launch.Location().Workspace.ID
	observed, ok := source.CachedProcess(workspace, ref)
	if !ok {
		return ResumeStatus{}, false
	}
	process := resumeProcess(observed, invocation.Kind, launch.Executable())
	if process.PID <= 0 {
		return ResumeStatus{}, false
	}
	read := readResumeStatus(invocation.Label, invocation.Kind, invocation.Conversation.RexRecorded(), process, a.rules, a.owned)
	read.Label = invocation.Label
	read.Server = paneResumeReason(source, workspace, string(ref.Pane))
	return read, true
}

func (a ResumeAssessment) watcherStatus(source staffingrex.PaneObservations, label string,
	block rexid.Block, pid int) (ResumeStatus, bool) {
	workspace, err := source.ResolveBlockSession(block)
	if err != nil {
		return ResumeStatus{}, false
	}
	observed, err := rexclient.ReadProcess(func(method string, out any) error {
		return source.ReadBlock(workspace.String(), block.String(), method, out)
	})
	if err != nil || observed.Foreground.PID != pid || !staffingrex.WatcherProcess(observed, "") {
		return ResumeStatus{}, false
	}
	read := readResumeStatus(label, agentkind.Kind{}, "", observed.Foreground, a.rules, a.owned)
	if read.Label == "" {
		return ResumeStatus{}, false
	}
	read.Server = paneResumeReason(source, workspace.String(), block.String())
	return read, true
}

func paneResumeReason(source staffingrex.PaneObservations, workspace, block string) rexrules.Reason {
	return ResumeReason(func(method string, out any) error { return source.ReadBlock(workspace, block, method, out) })
}
