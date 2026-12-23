package harness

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

	"golang.org/x/sys/unix"
)

// EnvRexResumeToken is scoped to the first process on a Rex terminal.
const EnvRexResumeToken = "OSC7577_TOKEN" //nolint:gosec // Environment variable name, not its credential.

// execRexMember saves the terminal credential and drops it from the
// inherited environment before replacing the launcher with the member.
func execRexMember(kind, stateDir, attempt string, args, resumeArgs []string) error {
	token := os.Getenv(EnvRexResumeToken)
	_ = os.Unsetenv(EnvRexResumeToken)
	bin, err := exec.LookPath(kind)
	if err != nil {
		return err
	}
	if cwd, err := os.Getwd(); err == nil && token != "" {
		_ = saveRexCredential(stateDir, attempt, rexCredential{
			Token: token, Cwd: cwd, PID: os.Getpid(), Args: resumeArgs,
		})
	}
	err = unix.Exec(bin, slices.Concat([]string{bin}, args), os.Environ())
	_ = ForgetRexCredential(stateDir, attempt)
	return err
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

func writeRexResumeFrame(frame []byte) {
	tty, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	if err != nil {
		return
	}
	defer func() { _ = tty.Close() }()
	_, _ = tty.Write(frame)
}

func reportExecResume(stateDir, attempt string, command []string, id string, pid int, at time.Time, send func([]byte)) {
	record, err := readRexCredential(stateDir, attempt)
	if err != nil || record.PID != pid || record.Token == "" || id == "" {
		return
	}
	args := slices.Concat(command, record.Args)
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

func makeRexAttemptDir(dir string) error {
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

func forgetRexAttemptDir(dir string) error {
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
