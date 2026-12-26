package app

import (
	"context"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/recovery/rexadapter"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func assessRexResumeFile(ctx context.Context, file rexrules.Config, here harness.Here) rexadapter.ResumeAssessment {
	managed := managedRexRuleSet(here)
	install := rexInstaller().InspectChecked(ctx, file, rexrules.Lua(managed))
	return rexadapter.AssessResume(file, here, managed, install)
}

func rexResumeWarning(assessment rexadapter.ResumeAssessment, observed rexadapter.ResumeStatus) (display.RexResumeWarning, bool) {
	reason, flags := assessment.Warning(observed)
	return display.RexResumeWarning{Member: observed.Label, Reason: reason, Flags: flags}, reason != ""
}

func readRexResumeAssessment(ctx context.Context) rexadapter.ResumeAssessment {
	file, err := rexrules.CheckConfig(ctx, "")
	if err != nil || file.Path == "" {
		return rexadapter.ResumeAssessment{}
	}
	here, err := localRexRuleContext()
	if err != nil {
		return rexadapter.ResumeAssessment{}
	}
	return assessRexResumeFile(ctx, file, here)
}

func runningRexResume(ctx context.Context, a rexadapter.ResumeAssessment, read session, reader *rexdriver.RexReader) []display.RexResumeWarning {
	if !a.Available() {
		return nil
	}
	watchers := turnfile.WatcherPanes(a.StateDir(), read.state.Name())
	var observations []rexadapter.ResumeStatus
	err := reader.ObservePanes(ctx, func(source staffingrex.PaneObservations) error {
		observations = a.ObservePanes(source, read.state.Staffing(), func(yield func(rexid.Block, int) bool) {
			for _, watcher := range watchers {
				if !yield(watcher.Block, watcher.PID) {
					break
				}
			}
		})
		return nil
	})
	if err != nil {
		return nil
	}
	var warnings []display.RexResumeWarning
	for _, observed := range observations {
		if warning, ok := rexResumeWarning(a, observed); ok {
			warnings = append(warnings, warning)
		}
	}
	return warnings
}

func checkPlannedRexResume(ctx context.Context, plan *Plan) {
	assessment := readRexResumeAssessment(ctx)
	if !assessment.Available() {
		return
	}
	for index := range plan.Members {
		member := &plan.Members[index]
		if warning, ok := rexResumeWarning(assessment, assessment.ForecastMember(member)); ok {
			plan.RexResumeWarnings = append(plan.RexResumeWarnings, warning)
		}
	}
	resolved := plan.Resolved
	command := watcherCommand(resolved.Instance.Name.String(), resolved.Project)
	cwd := resolved.Project.String()
	label := resolved.Instance.Name.Observation().Watcher().String()
	if warning, ok := rexResumeWarning(assessment, assessment.ForecastWatcher(label, command, cwd)); ok {
		plan.RexResumeWarnings = append(plan.RexResumeWarnings, warning)
	}
}
