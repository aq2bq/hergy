package agentcli

import (
	"cmp"
	"path/filepath"
	"slices"

	"github.com/aq2bq/hergy/internal/agentcli/transcript"
	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
)

// RexResume holds the command, rules, and process selection for a Rex restart.
type RexResume struct {
	Rule            func(Here) rexrules.Rule
	LaunchArgv      func(Here, Invocation) []string
	RestoreArgv     func([]string, string) []string
	ReportedSession func([]string) string
	SelectProcess   func(string, RexProcesses) RexProcessIdentity
	nativeProgram   string
}

// RexResume reports whether this driver defines how Rex restores its process.
func (d Driver) RexResume() (RexResume, bool) { return d.rexResume, d.rexResume.Rule != nil }

// RexResumeRules supplies the stable installation order for the driver's rules.
func RexResumeRules(here Here) []rexrules.Rule {
	var rules []rexrules.Rule
	kinds := KindChoices()
	slices.SortFunc(kinds, func(a, b KindChoice) int { return cmp.Compare(a.Name, b.Name) })
	for _, kind := range kinds {
		if resume, ok := driverNamed(kind.Name).RexResume(); ok {
			rules = append(rules, resume.Rule(here))
		}
	}
	return rules
}

// ForecastRexResume checks a prospective invocation without preparing any of
// the per-attempt files. The same argv builder is used for the actual launch.
func (d Driver) ForecastRexResume(here Here, member LaunchInput, rules, owned []rexrules.Rule) (rexrules.Mismatch, bool) {
	resume, ok := d.RexResume()
	if !ok {
		return rexrules.Mismatch{Reason: rexrules.NoRule}, false
	}
	in := Invocation{Member: member, Attempt: "pending", Env: member.instructionEnv()}
	in, _ = d.withInstructionInput(in, here.StateDir)
	cmd := resume.LaunchArgv(here, in)
	return d.CheckRexResume(rules, cmd, member.Cwd, ""), d.CheckRexResume(owned, cmd, member.Cwd, "").Fits()
}

// CheckRexResume checks the shape Rex will restore. The plan may start a
// launcher that runs the CLI, and the native program reports a resume command
// even if the original launch did not resume a session.
func (d Driver) CheckRexResume(rules []rexrules.Rule, argv []string, cwd, session string) rexrules.Mismatch {
	command := d.rexResumeCommand(argv, session)
	if len(command) == 0 {
		return rexrules.Mismatch{Reason: rexrules.NoRule}
	}
	return rexrules.CheckAny(rules, command, cwd)
}

func (d Driver) rexResumeCommand(argv []string, session string) []string {
	if resume, ok := d.RexResume(); ok {
		return resume.RestoreArgv(argv, session)
	}
	return nil
}

// ReportedSession extracts only a native session reference from a Rex resume command.
func (d Driver) ReportedSession(command []string) string {
	if resume, ok := d.RexResume(); ok {
		return resume.ReportedSession(command)
	}
	return ""
}

func nativeRexResume(program, option, wrapper string, rule func(Here) rexrules.Rule, launch func(Here, Invocation) []string) RexResume {
	return RexResume{
		Rule:          rule,
		LaunchArgv:    launch,
		nativeProgram: program,
		RestoreArgv: func(argv []string, session string) []string {
			return restoreNativeArgv(program, option, wrapper, argv, session)
		},
		ReportedSession: func(argv []string) string {
			return reportedNativeSession(program, option, argv, transcript.IsUUID)
		},
		SelectProcess: func(_ string, candidates RexProcesses) RexProcessIdentity {
			return selectNativeProcess(program, candidates)
		},
	}
}

func restoreNativeArgv(program, option, wrapper string, argv []string, session string) []string {
	if len(argv) == 0 {
		return nil
	}
	if wrapper != "" && len(argv) >= 4 && argv[1] == wrapper {
		argv = slices.Concat([]string{program}, argv[4:])
	}
	if filepath.Base(argv[0]) != program {
		return nil
	}
	args := argv[1:]
	if len(args) >= 2 && args[0] == option {
		if session == "" {
			session = args[1]
		}
		args = args[2:]
	}
	if session == "" {
		session = "00000000-0000-4000-8000-000000000000"
	}
	return slices.Concat([]string{program, option, session}, args)
}

func reportedNativeSession(program, option string, argv []string, validID func(string) bool) string {
	if len(argv) >= 3 && filepath.Base(argv[0]) == program && argv[1] == option && validID(argv[2]) {
		return argv[2]
	}
	return ""
}
