package agentcli

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
)

func TestCodexLaunchDefaultsAndProfileOverrides(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want []string
	}{
		{"fresh", nil, []string{"-C", "/project", "-c", "check_for_update_on_startup=false"}},
		{"looks like config without its option", []string{"check_for_update_on_startup=true"}, []string{"-C", "/project", "-c", "check_for_update_on_startup=false"}},
		{"directory", []string{"-C", "/override"}, []string{"-c", "check_for_update_on_startup=false"}},
		{"long directory and config", []string{"--cd=/elsewhere", "-c", "check_for_update_on_startup = true"}, nil},
		{"compact config", []string{"-ccheck_for_update_on_startup=true", "--cd", "/other"}, nil},
		{"notify in profile", []string{"-c", "notify=[]"}, []string{"-C", "/project", "-c", "check_for_update_on_startup=false"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := LaunchInput{Kind: agentkind.FromProfile("codex"), Cwd: "/project", Args: tc.args}
			s.Signal = Wire(s, "test", Here{Bin: "/bin/hergy"})
			s.ResumeArgs = []string{"resume", "session"}
			var got []string
			for i, arg := range s.Signal.Args {
				if arg == "-c" && i+1 < len(s.Signal.Args) && strings.HasPrefix(s.Signal.Args[i+1], "notify=") {
					break
				}
				got = append(got, arg)
			}
			if !slices.Equal(got, tc.want) || !slices.Equal(s.startArgs()[:2], []string{"resume", "session"}) {
				t.Fatalf("defaults %q, want %q; resume argv %q", got, tc.want, s.startArgs())
			}
		})
	}
}

func TestRexCredentialFileKeepsJSONKeys(t *testing.T) {
	dir := t.TempDir()
	record := rexCredential{
		Token: "fixture-token", Cwd: "/fixture", PID: 42, Args: []string{"-C", "/fixture"},
		ReportedID: "fixture-conversation",
	}
	if err := saveRexCredential(dir, "test-attempt", record); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(credentialDir(dir), credentialName("test-attempt")))
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"Token":"fixture-token","Cwd":"/fixture","PID":42,"Args":["-C","/fixture"],"ReportedID":"fixture-conversation"}` + "\n"
	if string(data) != want {
		t.Errorf("credential wire = %q, want %q", data, want)
	}
}

func TestRexCodexCredentialAndOSC(t *testing.T) {
	t.Setenv(EnvRexResumeToken, "")
	dir := t.TempDir()
	attempt := "test-attempt"
	now := time.Unix(123, 0)
	// A fictional credential is used only to verify the MAC.
	record := rexCredential{Token: strings.Repeat("x", 32), PID: 42, Cwd: "/work with spaces", Args: []string{"-C", "/work with spaces", "-c", "check_for_update_on_startup=false"}}
	if err := saveRexCredential(dir, attempt, record); err != nil {
		t.Fatal(err)
	}
	for path, mode := range map[string]fs.FileMode{
		credentialDir(dir): 0o700,
		filepath.Join(credentialDir(dir), credentialName(attempt)): 0o600,
	} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != mode {
			t.Fatalf("mode %o, want %o", info.Mode().Perm(), mode)
		}
	}
	var frame []byte
	reportRexCodexResume(dir, attempt, "conversation", 42, now, func(data []byte) bool { frame = data; return true })
	decoded := strings.TrimSuffix(strings.TrimPrefix(string(frame), "\x1b]7577;"), "\x1b\\")
	fields, mac, ok := strings.Cut(decoded, ":mac=")
	wantMAC := sha256.Sum256([]byte(fields + ":" + record.Token))
	argv, cwd, valid := strings.Cut(strings.TrimPrefix(fields, "pid=42:time=123:argv="), ":cwd=")
	if !ok || !valid || mac != hex.EncodeToString(wantMAC[:]) || strings.Contains(string(frame), record.Token) {
		t.Fatal("incorrect resume frame or MAC")
	}
	var args []string
	for part := range strings.SplitSeq(argv, ",") {
		data, err := base64.StdEncoding.DecodeString(part)
		if err != nil {
			t.Fatal("invalid argument encoding")
		}
		args = append(args, string(data))
	}
	if !slices.Equal(args, append([]string{"codex", "resume", "conversation"}, record.Args...)) ||
		cwd != base64.StdEncoding.EncodeToString([]byte(record.Cwd)) {
		t.Fatal("incorrect resume command or directory")
	}
	reportRexCodexResume(dir, attempt, "conversation", 43, now, func([]byte) bool { t.Error("different process reported"); return false })
	if err := os.Chmod(credentialDir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	reportRexCodexResume(dir, attempt, "conversation", 42, now, func([]byte) bool { t.Error("read a credential outside a private directory"); return false })
	if err := os.Chmod(credentialDir(dir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := ForgetRexCredential(dir, attempt); err != nil {
		t.Fatal(err)
	}
	reportRexCodexResume(dir, attempt, "conversation", 42, now, func([]byte) bool { t.Error("closed invocation reported"); return false })
}

func TestCodexRexResumeRuleCoversPlan(t *testing.T) {
	checkRexResumePlan(t, agentkind.FromProfile("codex"), []string{"--model", "fixture"}, func(Here) rexrules.Rule {
		return rexrules.Rule{
			Name: "codex", BuiltIn: true, Extend: true, Detect: true,
			Command: []rexrules.Word{rexrules.Literal("codex"), rexrules.Literal("resume"), rexrules.UUID()},
		}
	}, nil)
}
