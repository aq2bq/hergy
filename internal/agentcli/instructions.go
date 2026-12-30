package agentcli

import (
	"errors"
	"maps"
	"path/filepath"
	"slices"

	"github.com/aq2bq/hergy/internal/domain/instructions"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/statefile"
)

type systemInstructions struct {
	via         string
	unavailable func(LaunchInput, string) string
	arguments   func(string) []string
	target      func(stateDir, attempt string) instructionFile
	useFile     func(map[string]string, string)
}

type instructionFile struct {
	dir, path string
}

// InstructionMethod describes the system instruction delivery and update
// mechanism supported by this driver, before checking a member's settings.
func (d Driver) InstructionMethod() (instructions.Method, instructions.Refresh, string) {
	system := d.instructions
	switch {
	case system.arguments != nil:
		return instructions.Argument, instructions.Restart, system.via
	case system.target != nil:
		return instructions.File, instructions.NextTurn, system.via
	default:
		return instructions.Message, instructions.Resend, ""
	}
}

// PlanInstructions decides both how to install the rendered body and what chat
// input to send. A resumed argument-based CLI can retain its earlier system
// instructions until compaction, so it also receives the complete body in chat.
func (d Driver) PlanInstructions(start LaunchInput, body, lang string) instructions.Delivery {
	method, refresh, via := d.InstructionMethod()
	reason := ""
	switch {
	case method == instructions.Message:
		reason = "unsupported"
	case d.instructions.unavailable != nil:
		reason = d.instructions.unavailable(start, body)
	}
	if reason != "" {
		return instructions.Delivery{Method: instructions.Message, Body: body, Startup: body, Refresh: instructions.Resend, Reason: reason,
			ReasonDetail: i18n.T("instructions.reason." + reason)}
	}
	startup := body
	if method != instructions.Argument || len(start.ResumeArgs) == 0 {
		startup = string(i18n.Text(lang, "instructions.startup"))
	}
	return instructions.Delivery{Method: method, Via: via, Body: body, Startup: startup, Refresh: refresh}
}

func (d Driver) planWithInstructions(in Invocation) (Program, error) {
	delivery := in.Member.Instructions
	in.Member = d.withInstructionArgs(in.Member)
	if delivery == nil || delivery.Method != instructions.File {
		return d.plan(in)
	}
	system := d.instructions
	dir, err := statefile.DefaultDir()
	if err != nil {
		return Program{}, err
	}
	target := system.target(dir, in.Attempt)
	if system.useFile != nil {
		system.useFile(in.Env, filepath.Join(target.dir, target.path))
	}
	program, err := d.plan(in)
	if err != nil {
		return Program{}, err
	}
	if err := target.write(delivery.Body); err != nil {
		return Program{}, errors.Join(err, program.Discard())
	}
	return program, nil
}

func (d Driver) withInstructionArgs(start LaunchInput) LaunchInput {
	if delivery := start.Instructions; delivery != nil && delivery.Method == instructions.Argument {
		start.Args = slices.Concat(d.instructions.arguments(delivery.Body), start.Args)
	}
	return start
}

func (f instructionFile) write(body string) error {
	root, err := openPrivateRexDir(f.dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return root.WriteFile(f.path, []byte(body), 0o600)
}

func (s LaunchInput) instructionEnv() map[string]string {
	env := maps.Clone(s.Env)
	if env == nil {
		env = map[string]string{}
	}
	maps.Copy(env, s.Signal.Env)
	return env
}
