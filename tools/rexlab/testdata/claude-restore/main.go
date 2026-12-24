// Start the real Claude with delayed terminal replies for one native Rex restore.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

type fixture struct {
	Claude, Python, Relay string
}

type fault struct {
	Session, Block, Trace, OSC, DA string
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	binary, err := os.Executable()
	if err != nil {
		return err
	}
	root := filepath.Dir(filepath.Dir(binary))
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	block := os.Getenv("REX_BLOCK")
	if root != os.Getenv("REXLAB_ROOT") || cwd != filepath.Join(root, "p") ||
		os.Getenv("REX_SERVER") != "unix://"+filepath.Join(root, "r.sock") ||
		!strings.HasPrefix(block, "block:") {
		return fmt.Errorf("Claude restore fixture started outside its dedicated Rex lab")
	}

	var config fixture
	if err := load(filepath.Join(root, "claude-fixture.json"), &config); err != nil {
		return err
	}
	args := os.Args[1:]
	marker := filepath.Join(root, "claude-restore.json")
	var f fault
	if err := load(marker, &f); err != nil && !os.IsNotExist(err) {
		return err
	}
	if f.Block == block {
		for i := 0; i+1 < len(args); i++ {
			if args[i] != "--resume" || args[i+1] != f.Session {
				continue
			}
			if err := os.Rename(marker, marker+".used"); err != nil {
				return err
			}
			cmd := exec.Command(config.Python, append([]string{config.Relay, f.Trace, f.OSC, f.DA, config.Claude}, args...)...)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			return cmd.Run()
		}
	}
	return syscall.Exec(config.Claude, append([]string{config.Claude}, args...), os.Environ())
}

func load(path string, value any) error {
	source, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(source, value)
}
