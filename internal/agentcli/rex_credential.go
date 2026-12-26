package agentcli

import (
	"crypto/rand"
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
	Token      string   `json:"Token"`
	Cwd        string   `json:"Cwd"`
	PID        int      `json:"PID"`
	Args       []string `json:"Args"`
	ReportedID string   `json:"ReportedID,omitempty"`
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

// Lock the directory so replacing a credential file does not change the lock
// held by concurrent reports or by the attempt's cleanup.
func lockCredentialRoot(stateDir string) (*os.Root, func(), error) {
	root, err := openCredentialRoot(stateDir)
	if err != nil {
		return nil, nil, err
	}
	dir, err := root.Open(".")
	if err != nil {
		_ = root.Close()
		return nil, nil, err
	}
	closeRoot := func() { _ = dir.Close(); _ = root.Close() }
	if err := unix.Flock(int(dir.Fd()), unix.LOCK_EX); err != nil {
		closeRoot()
		return nil, nil, err
	}
	return root, closeRoot, nil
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
	return writeCredential(root, credentialName(attempt), record)
}

func writeCredential(root *os.Root, name string, record rexCredential) error {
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

func replaceCredential(root *os.Root, name string, record rexCredential) error {
	temp := name + "." + rand.Text()
	if err := writeCredential(root, temp, record); err != nil {
		return err
	}
	if err := root.Rename(temp, name); err != nil {
		_ = root.Remove(temp)
		return err
	}
	return nil
}

// ForgetRexCredential removes the closed invocation's credential.
func ForgetRexCredential(stateDir, attempt string) error {
	if attempt == "" {
		return nil
	}
	root, unlock, err := lockCredentialRoot(stateDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer unlock()
	err = root.Remove(credentialName(attempt))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func writeRexResumeFrame(frame []byte) bool {
	tty, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	if err != nil {
		return false
	}
	defer func() { _ = tty.Close() }()
	n, err := tty.Write(frame)
	return err == nil && n == len(frame)
}

// reportExecResume reports each conversation once on the process holding the
// credential. Rex provides a fresh terminal credential when it restores it.
func reportExecResume(stateDir, attempt string, prefix []string, id string, pid int, at time.Time, send func([]byte) bool) {
	if attempt == "" || id == "" {
		return
	}
	root, unlock, err := lockCredentialRoot(stateDir)
	if err != nil {
		return
	}
	defer unlock()
	name := credentialName(attempt)
	record, err := readRexCredential(root, name)
	if err != nil {
		return
	}
	if !refreshRexCredential(root, name, &record, pid) || record.Token == "" || record.ReportedID == id {
		return
	}
	if send(rexResumeFrame(slices.Concat(prefix, []string{id}, record.Args), record.Cwd, record.Token, pid, at)) {
		record.ReportedID = id
		_ = replaceCredential(root, name, record)
	}
}

func refreshRexCredential(root *os.Root, name string, record *rexCredential, pid int) bool {
	if record.PID == pid {
		return true
	}
	token := os.Getenv(EnvRexResumeToken)
	if token == "" {
		return false
	}
	record.PID, record.Token, record.ReportedID = pid, token, ""
	return replaceCredential(root, name, *record) == nil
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

func readRexCredential(root *os.Root, name string) (rexCredential, error) {
	file, err := root.Open(name)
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
