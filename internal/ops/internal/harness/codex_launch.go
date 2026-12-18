package harness

// Codex's launch defaults and its Rex resume report live together so the
// integration can be removed once Rex can report the conversation itself.
// https://github.com/aq2bq/home/issues/1

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/definition"
	"golang.org/x/sys/unix"
)

const codexUpdateSetting = "check_for_update_on_startup"

func codexDefaults(cwd string, profile []string) []string {
	var directory, update bool
	for i, arg := range profile {
		if arg == "--" {
			break
		}
		directory = directory || arg == "-C" || arg == "--cd" ||
			strings.HasPrefix(arg, "-C") || strings.HasPrefix(arg, "--cd=")
		key, _, ok := strings.Cut(codexConfigArg(profile, i), "=")
		update = update || (ok && strings.Trim(strings.TrimSpace(key), `"'`) == codexUpdateSetting)
	}
	var args []string
	if !directory && cwd != "" {
		args = append(args, "-C", cwd)
	}
	if !update {
		args = append(args, "-c", codexUpdateSetting+"=false")
	}
	return args
}

func codexConfigArg(args []string, i int) string {
	arg := args[i]
	if arg == "-c" || arg == "--config" {
		if i+1 < len(args) {
			return args[i+1]
		}
		return ""
	}
	if value, ok := strings.CutPrefix(arg, "--config="); ok {
		return value
	}
	if value, ok := strings.CutPrefix(arg, "-c"); ok {
		return strings.TrimPrefix(value, "=")
	}
	return ""
}

// RexCodexLauncher is the internal process entry point before Codex takes the PTY.
const RexCodexLauncher = "__rex-codex"

// EnvRexResumeToken is scoped to the first process on a Rex terminal.
const EnvRexResumeToken = "OSC7577_TOKEN" //nolint:gosec // Environment variable name, not its credential.

// RexCodexProgram wraps the member's Codex command. The notify retains its
// run identity even when Rex restores the program into a new environment.
func RexCodexProgram(bin, stateDir, generation, attempt string, start *definition.Start) []string {
	member := *start
	member.Signal.Args = slices.Clone(start.Signal.Args)
	for i, arg := range member.Signal.Args {
		if notify, ok := strings.CutPrefix(arg, "notify="); ok {
			var hook []string
			if json.Unmarshal([]byte(notify), &hook) == nil && len(hook) > 0 {
				env := rexTurnEnv(stateDir, generation, attempt)
				member.Signal.Args[i] = "notify=" + jsonText(append(env, hook...))
			}
		}
	}
	return slices.Concat([]string{bin, RexCodexLauncher, stateDir, attempt}, member.StartArgs())
}

// ExecRexCodex saves the terminal credential and replaces the launcher with
// Codex. A missing credential leaves the ordinary Codex launch available.
func ExecRexCodex(stateDir, attempt string, args []string) error {
	token := os.Getenv(EnvRexResumeToken)
	_ = os.Unsetenv(EnvRexResumeToken)
	bin, err := exec.LookPath("codex")
	if err != nil {
		return err
	}
	if cwd, err := os.Getwd(); err == nil && token != "" {
		_ = saveRexCredential(stateDir, attempt, rexCredential{
			Token: token, Cwd: cwd, PID: os.Getpid(), Args: codexResumeFlags(args),
		})
	}
	err = unix.Exec(bin, slices.Concat([]string{bin}, args), os.Environ())
	_ = ForgetRexCredential(stateDir, attempt)
	return err
}

func codexResumeFlags(args []string) []string {
	if len(args) >= 2 && args[0] == "resume" {
		return args[2:]
	}
	return args
}

type rexCredential struct {
	Token string
	Cwd   string
	PID   int
	Args  []string
}

func credentialDir(stateDir string) string {
	return filepath.Join(stateDir, "rex-codex")
}

func credentialName(attempt string) string {
	return fmt.Sprintf("%x.json", sha256.Sum256([]byte(attempt)))
}

func openCredentialRoot(stateDir string) (*os.Root, error) {
	return openPrivateRexDir(credentialDir(stateDir))
}

func openPrivateRexDir(dir string) (*os.Root, error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode().Perm() != 0o700 {
		return nil, fs.ErrPermission
	}
	return os.OpenRoot(dir)
}

func saveRexCredential(stateDir, attempt string, record rexCredential) error {
	dir := credentialDir(stateDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	root, err := openCredentialRoot(stateDir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	name := credentialName(attempt)
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	err = errors.Join(json.NewEncoder(file).Encode(record), file.Close())
	if err != nil {
		_ = root.Remove(name)
	}
	return err
}

// ForgetRexCredential removes the closed invocation's credential.
func ForgetRexCredential(stateDir, attempt string) error {
	if attempt == "" {
		return nil
	}
	root, err := openCredentialRoot(stateDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	err = root.Remove(credentialName(attempt))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// ReportRexCodexResume is best effort. The existing turn notification and
// session record stand even if the terminal cannot accept a resume report.
func ReportRexCodexResume(stateDir, attempt, id string, pid int, at time.Time) {
	reportRexCodexResume(stateDir, attempt, id, pid, at, writeRexResumeFrame)
}

func writeRexResumeFrame(frame []byte) {
	tty, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	if err != nil {
		return
	}
	defer func() { _ = tty.Close() }()
	_, _ = tty.Write(frame)
}

func reportRexCodexResume(stateDir, attempt, id string, pid int, at time.Time, send func([]byte)) {
	record, err := readRexCredential(stateDir, attempt)
	if err != nil || record.PID != pid || record.Token == "" || id == "" {
		return
	}
	args := slices.Concat([]string{"codex", "resume", id}, record.Args)
	send(rexResumeFrame(args, record.Cwd, record.Token, pid, at))
}

func rexResumeFrame(args []string, directory, token string, pid int, at time.Time) []byte {
	encoded := make([]string, len(args))
	for i, arg := range args {
		encoded[i] = base64.StdEncoding.EncodeToString([]byte(arg))
	}
	cwd := base64.StdEncoding.EncodeToString([]byte(directory))
	fields := fmt.Sprintf("pid=%d:time=%d:argv=%s:cwd=%s", pid, at.Unix(), strings.Join(encoded, ","), cwd)
	mac := sha256.Sum256([]byte(fields + ":" + token))
	return fmt.Appendf(nil, "\x1b]7577;%s:mac=%x\x1b\\", fields, mac)
}

func readRexCredential(stateDir, attempt string) (rexCredential, error) {
	root, err := openCredentialRoot(stateDir)
	if err != nil {
		return rexCredential{}, err
	}
	defer func() { _ = root.Close() }()
	file, err := root.Open(credentialName(attempt))
	if err != nil {
		return rexCredential{}, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return rexCredential{}, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		return rexCredential{}, fs.ErrPermission
	}
	var record rexCredential
	err = json.NewDecoder(io.LimitReader(file, 128*1024)).Decode(&record)
	return record, err
}
