package agentcli

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"

	"github.com/aq2bq/hergy/internal/domain/instructions"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/statefile"
)

type systemInstructions struct {
	via         string
	refresh     instructions.Refresh
	unavailable func(LaunchInput, string) string
	arguments   func(string) []string
	target      func(stateDir, attempt string) instructionFile
	useFile     func(*Invocation, string)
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
		return instructions.Argument, system.refresh, system.via
	case system.target != nil:
		return instructions.File, system.refresh, system.via
	default:
		return instructions.Message, instructions.Resend, ""
	}
}

// PlanInstructions decides both how to install the rendered body and what chat
// input to send. A resumed CLI whose instructions take effect on restart can retain its earlier system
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
	if refresh != instructions.Restart || len(start.ResumeArgs) == 0 {
		startup = string(i18n.Text(lang, "instructions.startup"))
	}
	return instructions.Delivery{Method: method, Via: via, Body: body, Startup: startup, Refresh: refresh}
}

func (d Driver) planWithInstructions(in Invocation) (Program, error) {
	delivery := in.Member.Instructions
	if delivery == nil || delivery.Method != instructions.File {
		in, _ = d.withInstructionInput(in, "")
		return d.plan(in)
	}
	dir, err := statefile.DefaultDir()
	if err != nil {
		return Program{}, err
	}
	in, target := d.withInstructionInput(in, dir)
	program, err := d.plan(in)
	if err != nil {
		return Program{}, err
	}
	if err := target.write(delivery.Body, false); err != nil {
		return Program{}, errors.Join(err, program.Discard())
	}
	return program, nil
}

func (d Driver) withInstructionInput(in Invocation, stateDir string) (Invocation, instructionFile) {
	delivery := in.Member.Instructions
	if delivery == nil {
		return in, instructionFile{}
	}
	system := d.instructions
	switch delivery.Method {
	case instructions.Message:
		return in, instructionFile{}
	case instructions.Argument:
		in.Member.Args = slices.Concat(system.arguments(delivery.Body), in.Member.Args)
	case instructions.File:
		target := system.target(stateDir, in.Attempt)
		if system.useFile != nil {
			system.useFile(&in, filepath.Join(target.dir, target.path))
		}
		return in, target
	}
	return in, instructionFile{}
}

// RewriteInstructions replaces the instructions of an existing file-based invocation.
func (d Driver) RewriteInstructions(stateDir, attempt, body string) error {
	if d.instructions.refresh != instructions.NextTurn || attempt == "" {
		return fs.ErrInvalid
	}
	return d.instructions.target(stateDir, attempt).write(body, true)
}

func (f instructionFile) write(body string, existing bool) error {
	root, err := openPrivateRexDir(f.dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if existing {
		info, err := root.Lstat(f.path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fs.ErrInvalid
		}
	}
	temporary := f.path + "." + rand.Text()
	defer func() { _ = root.Remove(temporary) }()
	if err := root.WriteFile(temporary, []byte(body), 0o600); err != nil {
		return err
	}
	return root.Rename(temporary, f.path)
}

func (s LaunchInput) instructionEnv() map[string]string {
	env := maps.Clone(s.Env)
	if env == nil {
		env = map[string]string{}
	}
	maps.Copy(env, s.Signal.Env)
	return env
}
