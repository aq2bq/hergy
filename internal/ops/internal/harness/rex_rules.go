package harness

import (
	"maps"
	"path/filepath"
	"slices"

	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/ops/internal/rexrules"
)

func claudeRexRule(Here) rexrules.Rule {
	return rexrules.Rule{
		Name: "claude", BuiltIn: true,
		Command: []rexrules.Word{rexrules.Literal("claude"), rexrules.Literal("--resume"), rexrules.UUID()},
	}
}

func codexRexRule(Here) rexrules.Rule {
	return rexrules.Rule{
		Name: "codex", BuiltIn: true, Extend: true, Detect: true,
		Command: []rexrules.Word{rexrules.Literal("codex"), rexrules.Literal("resume"), rexrules.UUID()},
		Flags: rexrules.Keep(
			"-c --config --enable --disable -m --model --local-provider -p --profile -s --sandbox -C --cd --add-dir -a --ask-for-approval",
			"--strict-config --oss --approve-for-me --dangerously-bypass-approvals-and-sandbox --dangerously-bypass-hook-trust --search --no-alt-screen --no-daemon",
		),
	}
}

func opencodeRexRule(here Here) rexrules.Rule {
	return rexrules.Rule{
		Name: "hergy-opencode", Detect: true,
		Command: []rexrules.Word{
			rexrules.Literal(here.Bin), rexrules.Literal(RexOpenCodeLauncher), rexrules.Literal(here.StateDir),
			rexrules.Name(), rexrules.Name(),
		},
	}
}

func agyRexRule(Here) rexrules.Rule {
	return rexrules.Rule{
		Name: "agy", Detect: true,
		Command: []rexrules.Word{rexrules.Literal("agy"), rexrules.Literal(agyConversation), rexrules.UUID()},
		Flags: rexrules.Keep("--add-dir --agent --effort --log-file --mode --model --project --settings",
			"--dangerously-skip-permissions --no-server --sandbox"),
	}
}

// RexResumeRule is this driver's rule for the command it asks Rex to restore.
func (d Driver) RexResumeRule(here Here) (rexrules.Rule, bool) {
	if d.rule == nil {
		return rexrules.Rule{}, false
	}
	return d.rule(here), true
}

// RexResumeRules supplies the stable installation order for the driver's rules.
func RexResumeRules(here Here) []rexrules.Rule {
	var rules []rexrules.Rule
	for _, kind := range slices.Sorted(maps.Keys(drivers)) {
		if rule, ok := Lookup(kind).RexResumeRule(here); ok {
			rules = append(rules, rule)
		}
	}
	return rules
}

// ForecastRexResume checks a prospective invocation without preparing any of
// the per-attempt files. The same argv builder is used for the actual launch.
func (d Driver) ForecastRexResume(here Here, member *definition.Start, rules, owned []rexrules.Rule) (rexrules.Mismatch, bool) {
	if d.rexCommand == nil {
		return rexrules.Mismatch{Reason: rexrules.NoRule}, false
	}
	cmd := d.rexCommand(here, Invocation{Member: member, Attempt: "pending", Env: make(map[string]string)})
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
	if len(argv) == 0 {
		return nil
	}
	resume, ok := d.resume.(nativeResume)
	if !ok {
		return nil
	}
	if d.entry.name != "" && len(argv) >= 4 && argv[1] == d.entry.name {
		if d.entry.name == RexOpenCodeLauncher {
			if session == "" {
				session = "ses_pending"
			}
			return openCodeResumeCommand(argv[0], argv[2], argv[3], session)
		}
		argv = slices.Concat([]string{d.kind}, argv[4:])
	}
	if filepath.Base(argv[0]) != d.kind || d.entry.name == RexOpenCodeLauncher {
		return nil
	}
	args := argv[1:]
	if len(args) >= 2 && args[0] == resume.option {
		if session == "" {
			session = args[1]
		}
		args = args[2:]
	}
	if session == "" {
		session = "00000000-0000-4000-8000-000000000000"
	}
	return slices.Concat([]string{d.kind, resume.option, session}, args)
}

func openCodeResumeCommand(bin, stateDir, attempt, session string) []string {
	return []string{bin, RexOpenCodeLauncher, stateDir, attempt, session}
}
