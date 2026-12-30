package agentcli

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/aq2bq/hergy/internal/agentcli/transcript"
	"github.com/aq2bq/hergy/internal/domain/instructions"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
	"github.com/aq2bq/hergy/internal/statefile"
	"golang.org/x/sys/unix"
)

const openCodeResumeOption = "--session"

var openCode = Driver{
	instructions: openCodeInstructions,
	profile:      openCodeProfile,
	rexResume: RexResume{
		Rule: opencodeRexRule, LaunchArgv: opencodeRexCommand, RestoreArgv: restoreOpenCodeArgv,
		ReportedSession: reportedOpenCodeSession, SelectProcess: selectOpenCodeProcess,
	},
	launchFiles: func(here Here) error { return WritePlugin(here.StateDir) },
	ready:       openCodeReady, plan: planOpenCode, forget: ForgetRexOpenCode,
	entry:      launchEntry{name: RexOpenCodeLauncher, run: RunRexOpenCode},
	hook:       Hook{wire: opencode, decode: decodeOpenCodeHook},
	transcript: readOpenCodeTranscript, resume: nativeResume{openCodeResumeOption, findOpenCodeSessions},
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

// Environment read by the OpenCode plugin and the inline config it loads.
const (
	EnvBin           = "HERGY_BIN"
	EnvTeam          = "HERGY_TEAM"
	EnvMember        = "HERGY_MEMBER"
	EnvConfigContent = "OPENCODE_CONFIG_CONTENT"
)

// OpenCode draws this row once the composer can submit the bootstrap. A narrow
// terminal may display only the model.
var openCodeModelRow = regexp.MustCompile(`(?m)^[ 	]*┃[ 	]+\S[^\n]*\n[ 	]*╹▀`)

func openCodeReady(state rexclient.Status, capture func() (string, error)) (rexclient.Status, error) {
	if state == rexclient.StatusIdle || state == rexclient.StatusDone {
		screen, err := capture()
		if err != nil || !openCodeModelRow.MatchString(screen) {
			return rexclient.StatusAbsent, err
		}
	}
	return state, nil
}

type sessionList func(context.Context, SessionEnvironment, []string) ([]byte, error)

func findOpenCodeSessions(ctx context.Context, start SessionEnvironment, _ []string) (map[string]bool, error) {
	return readOpenCodeSessionList(ctx, start, openCodeList)
}

func readOpenCodeSessionList(ctx context.Context, start SessionEnvironment, list sessionList) (map[string]bool, error) {
	args := []string{"session", "list", "--format", "json", "--max-count", "2147483647"}
	if slices.Contains(start.Args, "--standalone") {
		args = append(args, "--standalone")
	}
	raw, err := list(ctx, start, args)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	if rows == nil {
		return nil, fs.ErrInvalid
	}
	found := make(map[string]bool, len(rows))
	for _, row := range rows {
		if row.ID == "" {
			return nil, fs.ErrInvalid
		}
		found[row.ID] = true
	}
	return found, nil
}

func openCodeList(ctx context.Context, start SessionEnvironment, args []string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "opencode", args...) //nolint:gosec // Only the fixed session list command and flags are passed.
	cmd.Dir = start.Cwd
	cmd.Env = cmd.Environ()
	for name, value := range start.Env {
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	return cmd.Output()
}

func readOpenCodeTranscript(ctx context.Context, id string) (transcript.Records, error) {
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		home, _ := os.UserHomeDir()
		if home == "" {
			return transcript.Records{}, fs.ErrNotExist
		}
		data = filepath.Join(home, ".local", "share")
	}
	return transcript.ReadOpenCode(ctx, filepath.Join(data, "opencode", "opencode.db"), id)
}

func opencode(start LaunchInput, teamInstance string, here Here) Signal {
	if !slices.Contains(start.Args, "--standalone") {
		return Signal{Skipped: SkippedStandalone}
	}
	content, ok := withPlugin(start.Env[EnvConfigContent], PluginDir(here.StateDir))
	if !ok {
		return Signal{Skipped: SkippedEnv}
	}
	return Signal{Wired: true, Env: map[string]string{
		EnvConfigContent: content,
		EnvBin:           here.Bin,
		EnvTeam:          teamInstance,
		EnvMember:        start.Short,
	}}
}

// withPlugin is the profile's OPENCODE_CONFIG_CONTENT (empty: none) with
// hergy's plugin directory added to its "plugins"; false when the profile's is
// not a JSON object hergy can add to.
func withPlugin(content, dir string) (string, bool) {
	config := map[string]any{}
	if strings.TrimSpace(content) != "" {
		if err := json.Unmarshal([]byte(content), &config); err != nil || config == nil {
			return "", false
		}
	}
	var plugins []any
	switch have := config["plugins"].(type) {
	case nil:
	case []any:
		plugins = have
	default:
		return "", false
	}
	if !slices.Contains(plugins, any(dir)) {
		plugins = append(plugins, dir)
	}
	config["plugins"] = plugins
	return jsonText(config), true
}

//go:embed plugin.js
var plugin []byte

// pluginPackage names the plugin directory as a package, which is how opencode
// loads a local directory named in "plugins".
const pluginPackage = `{"name":"hergy-turns","version":"1.0.0","type":"module","main":"index.js"}` + "\n"

// PluginDir is the directory hergy's opencode plugin lives in, named in a
// wired member's OPENCODE_CONFIG_CONTENT: <stateDir>/opencode/hergy-turns.
func PluginDir(stateDir string) string {
	return filepath.Join(stateDir, "opencode", "hergy-turns")
}

// WritePlugin puts hergy's opencode plugin in PluginDir, as this hergy has it:
// index.js and its package.json. A file is written again whenever its text
// differs, so a newer hergy's plugin replaces an older one's and an unchanged
// one is left alone.
func WritePlugin(stateDir string) error {
	dir := PluginDir(stateDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for name, text := range map[string][]byte{"index.js": plugin, "package.json": []byte(pluginPackage)} {
		if err := writeIfChanged(filepath.Join(dir, name), text); err != nil {
			return err
		}
	}
	return nil
}

func writeIfChanged(path string, text []byte) error {
	if have, err := os.ReadFile(path); err == nil && bytes.Equal(have, text) {
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".hergy-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(text); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

var openCodeID = regexp.MustCompile(`^ses_[a-zA-Z0-9_-]{1,124}$`)

func decodeOpenCodeHook(_ context.Context, fields hookFields) (string, string, error) {
	id := fields.text("session_id")
	if !openCodeID.MatchString(id) {
		id = ""
	}
	return fields.text("last_assistant_message"), id, nil
}

func planOpenCode(in Invocation) (Program, error) {
	dir, err := statefile.DefaultDir()
	if err != nil {
		return Program{}, err
	}
	if err := PrepareRexOpenCode(dir, in.Attempt); err != nil {
		return Program{}, err
	}
	return Program{
		Command: opencodeRexCommand(Here{Bin: launcherExecutable(), StateDir: dir}, in),
		Discard: func() error { return ForgetRexOpenCode(dir, in.Attempt) },
	}, nil
}

// RexOpenCodeLauncher is the internal entry point for an OpenCode Rex block.
const RexOpenCodeLauncher = "__rex-opencode"

const (
	openCodeEnvKeys = "HERGY_OPENCODE_ENV_KEYS"
	openCodeReports = "HERGY_OPENCODE_REPORTS"
)

// RexOpenCodeProgram marks the supplied pane environment for the launcher to
// preserve. The one-use pane environment file carries the values on first boot.
func RexOpenCodeProgram(bin, stateDir, attempt string, start LaunchInput, env map[string]string) []string {
	delete(env, EnvRexResumeToken)
	delete(env, openCodeReports)
	delete(env, openCodeEnvKeys)
	env[openCodeEnvKeys] = strings.Join(slices.Sorted(maps.Keys(env)), ",")
	return slices.Concat([]string{bin, RexOpenCodeLauncher, stateDir, attempt}, start.startArgs())
}

func openCodeAttemptDir(stateDir, attempt string) string {
	return filepath.Join(stateDir, "rex-opencode", strings.TrimSuffix(credentialName(attempt), ".json"))
}

// PrepareRexOpenCode reserves the private directory before Rex launches the
// process. The launcher can write into it but cannot recreate a closed attempt.
func PrepareRexOpenCode(stateDir, attempt string) error {
	return makeRexAttemptDir(openCodeAttemptDir(stateDir, attempt))
}

// ForgetRexOpenCode removes a closed attempt's environment and report pipe.
func ForgetRexOpenCode(stateDir, attempt string) error {
	if attempt == "" {
		return nil
	}
	return forgetRexAttemptDir(openCodeAttemptDir(stateDir, attempt))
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
		reportRexOpenCode(bin, stateDir, attempt, id, cwd, token, os.Getpid(), time.Now(), func(frame []byte) { writeRexResumeFrame(frame) })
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
	send(rexResumeFrame(openCodeResumeCommand(bin, stateDir, attempt, id), cwd, token, pid, at))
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

func opencodeRexCommand(here Here, in Invocation) []string {
	return RexOpenCodeProgram(here.Bin, here.StateDir, in.Attempt, in.Member, in.Env)
}

func openCodeResumeCommand(bin, stateDir, attempt, session string) []string {
	return []string{bin, RexOpenCodeLauncher, stateDir, attempt, session}
}

func restoreOpenCodeArgv(argv []string, session string) []string {
	if len(argv) < 4 || argv[1] != RexOpenCodeLauncher {
		return nil
	}
	if session == "" {
		session = "ses_pending"
	}
	return openCodeResumeCommand(argv[0], argv[2], argv[3], session)
}

func reportedOpenCodeSession(argv []string) string {
	if len(argv) == 5 && filepath.Base(argv[0]) == "hergy" && argv[1] == RexOpenCodeLauncher && openCodeID.MatchString(argv[4]) {
		return argv[4]
	}
	return reportedNativeSession("opencode", openCodeResumeOption, argv, func(id string) bool {
		return openCodeID.MatchString(id) || transcript.IsUUID(id)
	})
}

func selectOpenCodeProcess(bin string, candidates RexProcesses) RexProcessIdentity {
	for _, candidate := range slices.Concat([]RexProcessIdentity{candidates.Foreground, candidates.Child}, candidates.Ancestors) {
		if candidate.PID > 0 && (candidate.Path == bin || candidate.Name == "hergy") {
			return candidate
		}
	}
	return RexProcessIdentity{}
}

var openCodeInstructions = systemInstructions{
	via:     "OPENCODE_CONFIG_CONTENT.instructions",
	refresh: instructions.NextTurn,
	unavailable: func(start LaunchInput, _ string) string {
		if !slices.Contains(start.Args, "--standalone") {
			return "standalone_required"
		}
		if _, _, ok := openCodeInstructionConfig(start.instructionEnv()[EnvConfigContent]); !ok {
			return "opencode_config_unreadable"
		}
		return ""
	},
	target: func(dir, attempt string) instructionFile {
		return instructionFile{dir: openCodeAttemptDir(dir, attempt), path: "instructions.md"}
	},
	useFile: func(in *Invocation, path string) {
		config, paths, _ := openCodeInstructionConfig(in.Env[EnvConfigContent])
		config["instructions"] = jsonValue(append(paths, path))
		in.Env[EnvConfigContent] = jsonText(config)
	},
}

func openCodeInstructionConfig(content string) (map[string]json.RawMessage, []string, bool) {
	config := map[string]json.RawMessage{}
	if strings.TrimSpace(content) != "" && (json.Unmarshal([]byte(content), &config) != nil || config == nil) {
		return nil, nil, false
	}
	var paths []string
	if value, ok := config["instructions"]; ok && json.Unmarshal(value, &paths) != nil {
		return nil, nil, false
	}
	return config, paths, true
}
