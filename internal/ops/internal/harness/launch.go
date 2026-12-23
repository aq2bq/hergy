package harness

import (
	"errors"
	"os"
	"slices"

	"github.com/aq2bq/hergy/internal/definition"
)

// Invocation carries a reserved attempt and its frame environment.
type Invocation struct {
	Member                    *definition.Start
	Team, Generation, Attempt string
	Env                       map[string]string
}

// Program is the command to start. Discard releases files prepared for a
// program that could not have started.
type Program struct {
	Command []string
	Discard func() error
}

// Plan prepares this invocation and returns its command.
func (d Driver) Plan(in Invocation) (Program, error) {
	if d.plan != nil {
		return d.plan(in)
	}
	return directProgram(in), nil
}

func directProgram(in Invocation) Program {
	return Program{Command: slices.Concat([]string{in.Member.Kind}, in.Member.StartArgs())}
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
	legacy string
	run    func(bin, stateDir, attempt string, args []string) (int, error)
}

const rexHarnessLauncher = "__rex-harness"

// RunInternal handles launch entries, including commands in older Rex records.
func RunInternal(bin string, argv []string) (handled bool, exit int, err error) {
	if len(argv) == 0 {
		return false, 0, nil
	}
	if argv[0] == rexHarnessLauncher {
		if len(argv) < 4 {
			return true, 1, nil
		}
		entry := Lookup(argv[1]).entry
		if entry.run == nil {
			return true, 1, errors.New("unknown harness launcher")
		}
		code, err := entry.run(bin, argv[2], argv[3], argv[4:])
		return true, code, err
	}
	for _, driver := range drivers {
		entry := driver.entry
		if entry.legacy != "" && argv[0] == entry.legacy {
			if len(argv) < 3 {
				return true, 1, nil
			}
			code, err := entry.run(bin, argv[1], argv[2], argv[3:])
			return true, code, err
		}
	}
	return false, 0, nil
}
