package rexadapter

import (
	"path/filepath"
	"slices"

	"github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
	"github.com/aq2bq/hergy/internal/staffing"
)

// ResumeStatus carries the two independent resume checks for a live pane.
type ResumeStatus struct {
	Label   string
	File    rexrules.Mismatch
	Managed bool
	Server  rexrules.Reason
}

// ReadResumeStatus compares a live process with the configured and managed rules.
func ReadResumeStatus(label string, kind agentkind.Kind, conversation staffing.ConversationRef,
	process rexclient.ProcessIdentity, rules, owned []rexrules.Rule) ResumeStatus {
	var read ResumeStatus
	read.File, _ = rexclient.CheckLocalArgs(process.PID, func(argv []string) rexrules.Mismatch {
		if kind.IsZero() && (len(argv) < 2 || argv[1] != "turns") {
			return rexrules.Mismatch{}
		}
		read.Label = label
		read.Managed = checkPlacedResume(kind, conversation, owned, argv, process).Fits()
		return checkPlacedResume(kind, conversation, rules, argv, process)
	})
	return read
}

// ResumeProcess selects the candidate whose command the driver can restore.
func ResumeProcess(p rexclient.Process, kind agentkind.Kind, bin string, watcher bool) rexclient.ProcessIdentity {
	if p.LastExit != nil || p.Foreground.PID <= 0 {
		return rexclient.ProcessIdentity{}
	}
	if kind.IsZero() {
		if watcher {
			return p.Foreground
		}
		return rexclient.ProcessIdentity{}
	}
	return agentcli.Lookup(kind).ResumeProcess(bin, agentcli.RexProcesses{
		Foreground: p.Foreground, Child: p.Child, Ancestors: p.Ancestors,
	})
}

func checkPlacedResume(kind agentkind.Kind, conversation staffing.ConversationRef, rules []rexrules.Rule, argv []string, process rexclient.ProcessIdentity) rexrules.Mismatch {
	if !kind.IsZero() {
		return agentcli.Lookup(kind).CheckRexResume(rules, argv, process.Cwd, string(conversation))
	}
	if len(argv) != 0 && argv[0] == filepath.Base(process.Path) && filepath.IsAbs(process.Path) {
		argv = slices.Clone(argv)
		argv[0] = process.Path
	}
	return rexrules.CheckWatcher(rules, argv, process.Cwd)
}

// Warning reports the applicable diagnostic from the file and server observations.
func (s ResumeStatus) Warning(incomplete bool, install rexrules.InstallState) (rexrules.Reason, []string) {
	file, managed, server := s.File, s.Managed, s.Server
	reason, flags := file.Reason, file.Flags
	switch {
	case incomplete:
		reason, flags = "config_incomplete", nil
	case file.Uncertain || reason == "":
		reason, flags = server, nil
	case managed && (reason == rexrules.NoRule || reason == rexrules.FlagNotListed):
		switch install {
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
	return reason, flags
}

// ResumeAssessment pairs the configuration and installation observations used
// to assess planned commands or commands read from already running panes.
type ResumeAssessment struct {
	here       agentcli.Here
	rules      []rexrules.Rule
	owned      []rexrules.Rule
	install    rexrules.InstallState
	incomplete bool
	available  bool
}

// AssessResume prepares the effective rules and the managed rules applicable
// to this configuration.
func AssessResume(file rexrules.Config, here agentcli.Here, managed []rexrules.Rule, install rexrules.InstallState) ResumeAssessment {
	owned := slices.DeleteFunc(slices.Clone(managed), func(rule rexrules.Rule) bool {
		return rule.BuiltIn && (!rule.Extend || !file.HasRule(rule.Name))
	})
	return ResumeAssessment{here: here, rules: file.EffectiveRules(), owned: owned, install: install,
		incomplete: file.Incomplete(), available: true}
}

// Available reports whether Rex configuration could be read.
func (a ResumeAssessment) Available() bool { return a.available }

// StateDir locates the watcher records for the assessed installation.
func (a ResumeAssessment) StateDir() string { return a.here.StateDir }

// Rules supplies the effective and applicable managed rules for a pane read.
func (a ResumeAssessment) Rules() (effective, managed []rexrules.Rule) { return a.rules, a.owned }

// ForecastMember checks the command planned for a member.
func (a ResumeAssessment) ForecastMember(member *staffing.MemberStart) ResumeStatus {
	file, managed := agentcli.Lookup(member.Kind).ForecastRexResume(a.here, member, a.rules, a.owned)
	return ResumeStatus{Label: member.Name.String(), File: file, Managed: managed}
}

// ForecastWatcher checks the command planned for the turn watcher.
func (a ResumeAssessment) ForecastWatcher(label string, command []string, cwd string) ResumeStatus {
	return ResumeStatus{Label: label, File: rexrules.CheckWatcher(a.rules, command, cwd),
		Managed: rexrules.CheckWatcher(a.owned, command, cwd).Fits()}
}

// Warning interprets a command observation in light of the configuration.
func (a ResumeAssessment) Warning(observed ResumeStatus) (rexrules.Reason, []string) {
	return observed.Warning(a.incomplete, a.install)
}
