package agentcli

import (
	"errors"
	"os"
	"slices"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/instructions"
)

// LaunchInput is the agent configuration the driver uses to wire a hook and
// build its command. Args and Env belong to the profile, and Signal contains
// the driver additions.
type LaunchInput struct {
	Kind         agentkind.Kind
	Short, Cwd   string
	Args         []string
	Env          map[string]string
	ResumeArgs   []string
	Signal       Signal
	Instructions *instructions.Delivery
}

func (s LaunchInput) startArgs() []string {
	if len(s.ResumeArgs) == 0 && len(s.Signal.Args) == 0 {
		return s.Args
	}
	return slices.Concat(s.ResumeArgs, s.Args, s.Signal.Args)
}

// Invocation carries a reserved attempt and its frame environment.
type Invocation struct {
	Member                        LaunchInput
	Instance, Generation, Attempt string
	Env                           map[string]string
}

// Program is the command to start. Discard releases the prepared files when
// placement fails.
type Program struct {
	Command []string
	Discard func() error
}

// Plan prepares this invocation and returns its command.
func (d Driver) Plan(in Invocation) (Program, error) {
	if d.plan != nil {
		return d.planWithInstructions(in)
	}
	return directProgram(in), nil
}

func directProgram(in Invocation) Program {
	return Program{Command: slices.Concat([]string{in.Member.Kind.String()}, in.Member.startArgs())}
}

// Forget removes the files belonging to a closed attempt.
func (d Driver) Forget(stateDir, attempt string) error {
	if d.forget != nil {
		return d.forget(stateDir, attempt)
	}
	return nil
}

func launcherExecutable() string {
	bin, err := os.Executable()
	if err != nil {
		return "hergy"
	}
	return bin
}

type launchEntry struct {
	name string
	run  func(bin, stateDir, attempt string, args []string) (int, error)
}

// RunInternal handles launch entries, including commands in older Rex records.
func RunInternal(bin string, argv []string) (handled bool, exit int, err error) {
	if len(argv) == 0 {
		return false, 0, nil
	}
	for _, driver := range drivers {
		entry := driver.entry
		if entry.name != "" && argv[0] == entry.name {
			if len(argv) < 3 {
				return true, 1, nil
			}
			code, err := entry.run(bin, argv[1], argv[2], argv[3:])
			return true, code, err
		}
	}
	return false, 0, nil
}

// LaunchFiles supplies shared files needed by this driver.
func (d Driver) LaunchFiles() (func(Here) error, bool) {
	return d.launchFiles, d.launchFiles != nil
}

// PrepareLaunchFiles refreshes the shared files for all integrated agents.
// Some operation paths prepare them before the member's kind is known.
func PrepareLaunchFiles(here Here) error {
	var result error
	for _, driver := range drivers {
		if prepare, ok := driver.LaunchFiles(); ok {
			if err := prepare(here); err != nil {
				result = errors.Join(result, err)
			}
		}
	}
	return result
}
