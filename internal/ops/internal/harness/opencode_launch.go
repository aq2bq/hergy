package harness

// Remove this launcher once OpenCode can report its own conversation to Rex
// and Rex can restore the environment the program needs.
// https://github.com/aq2bq/home/issues/1

import (
	"bufio"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/aq2bq/hergy/internal/definition"
	"golang.org/x/sys/unix"
)

// RexOpenCodeLauncher is the internal entry point for an OpenCode Rex block.
const RexOpenCodeLauncher = "__rex-opencode"

const (
	openCodeEnvKeys = "HERGY_OPENCODE_ENV_KEYS"
	openCodeReports = "HERGY_OPENCODE_REPORTS"
)

// RexOpenCodeProgram marks the supplied pane environment for the launcher to
// preserve. The one-use pane environment file carries the values on first boot.
func RexOpenCodeProgram(bin, stateDir, attempt string, start *definition.Start, env map[string]string) []string {
	delete(env, EnvRexResumeToken)
	delete(env, openCodeReports)
	delete(env, openCodeEnvKeys)
	env[openCodeEnvKeys] = strings.Join(slices.Sorted(maps.Keys(env)), ",")
	return slices.Concat([]string{bin, RexOpenCodeLauncher, stateDir, attempt}, start.StartArgs())
}

func openCodeAttemptDir(stateDir, attempt string) string {
	return filepath.Join(stateDir, "rex-opencode", strings.TrimSuffix(credentialName(attempt), ".json"))
}

// PrepareRexOpenCode reserves the private directory before Rex launches the
// process. The launcher can write into it but cannot recreate a closed attempt.
func PrepareRexOpenCode(stateDir, attempt string) error {
	dir := openCodeAttemptDir(stateDir, attempt)
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return err
	}
	root, err := openPrivateRexDir(filepath.Dir(dir))
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return root.Mkdir(filepath.Base(dir), 0o700)
}

// ForgetRexOpenCode removes a closed attempt's environment and report pipe.
func ForgetRexOpenCode(stateDir, attempt string) error {
	if attempt == "" {
		return nil
	}
	dir := openCodeAttemptDir(stateDir, attempt)
	root, err := openPrivateRexDir(filepath.Dir(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return root.RemoveAll(filepath.Base(dir))
}

// RunRexOpenCode runs the child on the inherited terminal. Only the parent
// writes resume reports, using the current terminal's credential and own PID.
func RunRexOpenCode(bin, stateDir, attempt string, args []string) (int, error) {
	token := os.Getenv(EnvRexResumeToken)
	_ = os.Unsetenv(EnvRexResumeToken)
	cwd, err := os.Getwd()
	if err != nil {
		return 1, err
	}
	dir := openCodeAttemptDir(stateDir, attempt)
	root, err := openPrivateRexDir(dir)
	if err != nil {
		return 1, err
	}
	defer func() { _ = root.Close() }()

	keys, hasPaneEnv := os.LookupEnv(openCodeEnvKeys)
	_ = os.Unsetenv(openCodeEnvKeys)
	var current string
	switch {
	case len(args) == 1 && openCodeID.MatchString(args[0]):
		if err := restoreOpenCodeEnv(root); err != nil {
			return 1, err
		}
		current, args = args[0], []string{"--standalone", "--session", args[0]}
	case hasPaneEnv:
		if err := saveOpenCodeEnv(root, keys); err != nil {
			return 1, err
		}
		current = openCodeSessionArg(args)
	default:
		return 1, fs.ErrInvalid
	}
	report := func(id string) {
		reportRexOpenCode(bin, stateDir, attempt, id, cwd, token, os.Getpid(), time.Now(), writeRexResumeFrame)
	}
	if current != "" {
		report(current)
	}
	cmd := exec.Command("opencode", args...) //nolint:gosec // The member's configured OpenCode arguments.
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return runOpenCodeChild(cmd, dir, current, report)
}

func openCodeSessionArg(args []string) string {
	for i, arg := range args {
		if arg == "--" {
			break
		}
		key, id, inline := strings.Cut(arg, "=")
		if key != "--session" && key != "-s" {
			continue
		}
		if !inline && i+1 < len(args) {
			id = args[i+1]
		}
		if openCodeID.MatchString(id) {
			return id
		}
	}
	return ""
}

func saveOpenCodeEnv(root *os.Root, keys string) error {
	env := make(map[string]string)
	for key := range strings.SplitSeq(keys, ",") {
		if key == EnvRexResumeToken || key == openCodeEnvKeys || key == openCodeReports {
			continue
		}
		if value, ok := os.LookupEnv(key); ok {
			env[key] = value
		}
	}
	file, err := root.OpenFile("env.json", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	err = errors.Join(json.NewEncoder(file).Encode(env), file.Close())
	if err != nil {
		_ = root.Remove("env.json")
	}
	return err
}

func restoreOpenCodeEnv(root *os.Root) error {
	file, err := root.Open("env.json")
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		return fs.ErrPermission
	}
	var env map[string]string
	if err := json.NewDecoder(file).Decode(&env); err != nil {
		return err
	}
	for key, value := range env {
		if key != EnvRexResumeToken {
			if err := os.Setenv(key, value); err != nil {
				return err
			}
		}
	}
	return nil
}

func reportRexOpenCode(bin, stateDir, attempt, id, cwd, token string, pid int, at time.Time, send func([]byte)) {
	if token == "" || !openCodeID.MatchString(id) {
		return
	}
	send(rexResumeFrame([]string{bin, RexOpenCodeLauncher, stateDir, attempt, id}, cwd, token, pid, at))
}

func runOpenCodeChild(cmd *exec.Cmd, dir, current string, report func(string)) (int, error) {
	path := filepath.Join(dir, "session")
	if err := unix.Mkfifo(path, 0o600); err != nil && !errors.Is(err, fs.ErrExist) {
		return 1, err
	}
	// Opening both ends lets the reader stay open between plugin reports.
	// Use NewFile to register the nonblocking FIFO with Go's poller on
	// Darwin. OpenFile skips FIFOs there due to kqueue's last-writer EOF
	// behavior, which does not apply while we hold the write end.
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return 1, err
	}
	pipe := os.NewFile(uintptr(fd), path)
	defer func() { _ = pipe.Close() }()
	if err := checkReportPipe(pipe); err != nil {
		return 1, err
	}
	cmd.Env = append(cmd.Environ(), openCodeReports+"="+path)

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGHUP, syscall.SIGINT, syscall.SIGQUIT, syscall.SIGTERM)
	defer signal.Stop(signals)
	if err := cmd.Start(); err != nil {
		return 1, err
	}

	exit := make(chan error, 1)
	go func() { exit <- cmd.Wait() }()
	done := make(chan struct{})
	reports := make(chan string)
	go readOpenCodeReports(pipe, reports, done)
	defer close(done)
	for {
		select {
		case sig := <-signals:
			_ = cmd.Process.Signal(sig)
		case id := <-reports:
			if id != current {
				report(id)
				current = id
			}
		case err := <-exit:
			return openCodeExit(err)
		}
	}
}

func checkReportPipe(pipe *os.File) error {
	info, err := pipe.Stat()
	if err == nil && (info.Mode()&os.ModeNamedPipe == 0 || info.Mode().Perm() != 0o600) {
		return fs.ErrPermission
	}
	return err
}

func readOpenCodeReports(pipe *os.File, reports chan<- string, done <-chan struct{}) {
	scanner := bufio.NewScanner(pipe)
	for scanner.Scan() {
		if id := scanner.Text(); openCodeID.MatchString(id) {
			select {
			case reports <- id:
			case <-done:
				return
			}
		}
	}
}

func openCodeExit(err error) (int, error) {
	if err == nil {
		return 0, nil
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		status := exit.Sys().(syscall.WaitStatus)
		if status.Signaled() {
			return 128 + int(status.Signal()), nil
		}
		return exit.ExitCode(), nil
	}
	return 1, err
}
