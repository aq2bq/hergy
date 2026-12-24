package ops

import (
	"context"
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/harness"
	"github.com/aq2bq/hergy/internal/ops/internal/host"
	"github.com/aq2bq/hergy/internal/ops/internal/rexrules"
	"github.com/aq2bq/hergy/internal/ops/internal/turns"
)

// RexResumeWarning explains why Rex may not restore one member or the watcher.
// The only details from argv are flag names.
type RexResumeWarning struct {
	Member string          `json:"member"`
	Reason rexrules.Reason `json:"reason"`
	Flags  []string        `json:"flags,omitempty"`
}

// Text renders a warning with only the member, reason and flag names.
func (w RexResumeWarning) Text() string {
	reason := string(w.Reason)
	switch w.Reason {
	case rexrules.NoRule, rexrules.FlagNotListed, rexrules.FlagValue, rexrules.ExtraArgument, rexrules.WrongDir,
		"config_incomplete", "rules_missing", "rules_broken", "rules_outdated", "rules_unloaded":
		reason = i18n.T("rex.resume.reason." + reason)
	}
	if len(w.Flags) > 0 {
		reason = i18n.Tf("rex.resume.reason_flags", reason, strings.Join(w.Flags, ", "))
	}
	if slices.Contains([]rexrules.Reason{"rules_missing", "rules_outdated", "rules_unloaded", "rules_broken"}, w.Reason) {
		reason = i18n.Tf("rex.resume.install_hint", reason)
	}
	return i18n.Tf("rex.resume.warning", w.Member, reason)
}

type rexResumeAssessment struct {
	here       harness.Here
	rules      []rexrules.Rule
	owned      []rexrules.Rule
	install    rexrules.InstallState
	incomplete bool
	available  bool
}

func readRexResumeAssessment(ctx context.Context) rexResumeAssessment {
	file, err := host.CheckRexConfig(ctx, "")
	if err != nil || file.Path == "" {
		return rexResumeAssessment{}
	}
	here, err := localRexRuleContext()
	if err != nil {
		return rexResumeAssessment{}
	}
	return assessRexResumeFile(ctx, file, here)
}

func assessRexResumeFile(ctx context.Context, file rexrules.Config, here harness.Here) rexResumeAssessment {
	managed := managedRexRuleSet(here)
	assessment := rexResumeAssessment{here: here, rules: file.EffectiveRules(), incomplete: file.Incomplete(), available: true,
		install: rexInstaller().InspectChecked(ctx, file, rexrules.Lua(managed))}
	assessment.owned = slices.DeleteFunc(managed, func(rule rexrules.Rule) bool {
		return rule.BuiltIn && (!rule.Extend || !file.HasRule(rule.Name))
	})
	return assessment
}

func (a rexResumeAssessment) warning(member string, file rexrules.Mismatch, managed bool, server rexrules.Reason) (RexResumeWarning, bool) {
	reason, flags := file.Reason, file.Flags
	switch {
	case a.incomplete:
		reason, flags = "config_incomplete", nil
	case file.Uncertain || reason == "":
		reason, flags = server, nil
	case managed && (reason == rexrules.NoRule || reason == rexrules.FlagNotListed):
		switch a.install {
		case rexrules.Missing:
			reason = "rules_missing"
		case rexrules.Broken:
			reason = "rules_broken"
		case rexrules.Outdated:
			reason = "rules_outdated"
		case rexrules.Unloaded:
			reason = "rules_unloaded"
		case rexrules.Unmanaged, rexrules.Installed:
			// Keep the command mismatch when the managed file is usable or belongs to the user.
		}
	}
	return RexResumeWarning{Member: member, Reason: reason, Flags: flags}, reason != ""
}

func (a rexResumeAssessment) running(ctx context.Context, read session, reader *host.RexReader) []RexResumeWarning {
	if !a.available {
		return nil
	}
	watchers := turns.WatcherPanes(a.here.StateDir, read.state.Name())
	observations, err := reader.RexResumeStatuses(ctx, read.state, watchers, a.rules, a.owned)
	if err != nil {
		return nil
	}
	var warnings []RexResumeWarning
	for _, observed := range observations {
		if warning, ok := a.warning(observed.Label, observed.File, observed.Managed, observed.Server); ok {
			warnings = append(warnings, warning)
		}
	}
	return warnings
}

func checkPlannedRexResume(ctx context.Context, plan *Plan) {
	assessment := readRexResumeAssessment(ctx)
	if !assessment.available {
		return
	}
	for index := range plan.Members {
		member := &plan.Members[index]
		file, managed := harness.Lookup(member.Kind).ForecastRexResume(assessment.here, member, assessment.rules, assessment.owned)
		if warning, ok := assessment.warning(member.Name.String(), file, managed, ""); ok {
			plan.RexResumeWarnings = append(plan.RexResumeWarnings, warning)
		}
	}
	resolved := plan.Resolved
	command := watcherCommand(resolved.Team.Name.String(), resolved.Project)
	cwd := resolved.Project.String()
	file := rexrules.CheckWatcher(assessment.rules, command, cwd)
	managed := rexrules.CheckWatcher(assessment.owned, command, cwd).Fits()
	if warning, ok := assessment.warning(resolved.Team.Name.Observation().Watcher().String(), file, managed, ""); ok {
		plan.RexResumeWarnings = append(plan.RexResumeWarnings, warning)
	}
}
