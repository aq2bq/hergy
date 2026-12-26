package app

import (
	"context"
	"errors"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/display/hqprogress"
	"github.com/aq2bq/hergy/internal/i18n"
)

// This file applies the drift between the saved templates and the running
// team instances (d-36ef): the screens' POST /api/apply. The operation is the one sheet a
// person works with; what hergy does for each member follows from the drift the
// reading found (ApplyMember.How). The work goes on after the answer, so the
// sheet reads its progress and any startup question the way it reads a start's.

// ApplyMembers is POST /api/apply: apply the drift to the named members, by
// agent name. Nothing is applied when one named member has nothing to apply or
// cannot be applied now: the sheet sends what it read, and a refusal names the
// members to look at.
func (h *hqRead) ApplyMembers(names []string) (hqprogress.Launch, error) {
	ctx, cancel := context.WithCancel(h.context())
	type answer struct {
		launch hqprogress.Launch
		err    error
	}
	ready := make(chan answer, 1)
	go func() {
		defer cancel()
		var op *hqprogress.Operation
		input := h.applyInput(names, func(event Event) {
			if op != nil {
				observeApply(op, event)
			}
		})
		input.Accepted = func(selection ApplySelection) {
			op = h.launches.Start(applyLaunch(selection.Selected), selection.Instances(), cancel, "")
			ready <- answer{launch: op.Snapshot()}
		}
		_, err := Apply(ctx, input)
		if op == nil {
			ready <- answer{err: hqOperationError(err)}
			return
		}
		finishOperation(ctx, op, err)
	}()
	result := <-ready
	return result.launch, result.err
}

func (h *hqRead) applyInput(names []string, observe func(Event)) ApplyInput {
	return ApplyInput{Now: h.act.clock, Env: h.act.env, Views: h.act.projectViews(), read: func() session { return h.act.readActivity() },
		Selection: staffing.ApplySelectionInput{Names: names, Policy: staffing.RequireWholeSelection}, Timeout: staffing.DefaultStartupTimeoutMS, Observe: observe, Locks: h.locks}
}
func observeApply(op *hqprogress.Operation, event Event) {
	if event.Progress != nil {
		display.ObserveLaunch(op, *event.Progress)
	}
	if event.Applied != nil {
		op.AddStep("member", display.ApplyProgress(event.Applied.Member.Plan.Action(), event.Applied.Member.Start.Short.String()))
	}
}

// applyLaunch is the answer's starting state: the team instances and members it applies,
// and nothing else. A request of one team instance names it; one that spans team instances leaves
// the team instance and its project empty, because naming one would be a lie about the
// other.
func applyLaunch(selected []PlannedMember) hqprogress.Launch {
	launch := hqprogress.Launch{
		Action: display.ActionApply, Phase: "starting", Steps: []hqprogress.Step{},
		Members: shortsOfStarts(selected),
	}
	first := selected[0].Instance
	same := true
	for _, member := range selected {
		if member.Instance.Name != first.Name {
			same = false
			break
		}
	}
	if same {
		launch.Instance = first.Name.String()
		launch.Template = first.Template
		launch.Project = first.Project
		launch.ProjectName = first.ProjectName
		launch.Place = first.Place.API()
		launch.Workspace = hqprogress.Workspace{ID: first.WorkspaceID, Label: first.WorkspaceLabel}
		launch.Tab = hqprogress.Tab{ID: first.TabID, Label: first.Name.String()}
	}
	return launch
}

// shortsOfStarts is the selected members as a person reads them.
func shortsOfStarts(members []PlannedMember) []string {
	out := make([]string, 0, len(members))
	for _, member := range members {
		out = append(out, member.Start.Short.String())
	}
	return out
}

// ApplyMembers is POST /api/apply on the activity reading: the headquarters
// keeps the progress, as it does for a start.
func (a *Reader) ApplyMembers(names []string) (hqprogress.Launch, error) {
	if a.hq == nil || a.hq.launches == nil {
		return hqprogress.Launch{}, errors.New(i18n.T("web.error.no_hq"))
	}
	return a.hq.ApplyMembers(names)
}
