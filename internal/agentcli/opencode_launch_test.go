package agentcli

import (
	"encoding/base64"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
	"go.uber.org/goleak"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func TestRexOpenCodeResumeCommandOnlyNamesInvocation(t *testing.T) {
	var frame []byte
	reportRexOpenCode("/path with spaces/hergy", "/state", "attempt", "ses_fixture", "/work", "fictional", 42, time.Unix(123, 0), func(data []byte) {
		frame = data
	})
	body := strings.TrimPrefix(string(frame), "\x1b]7577;pid=42:time=123:argv=")
	encoded, _, ok := strings.Cut(body, ":cwd=")
	if !ok || strings.Contains(body, "fictional") {
		t.Fatal("invalid OpenCode resume frame")
	}
	var argv []string
	for part := range strings.SplitSeq(encoded, ",") {
		value, err := base64.StdEncoding.DecodeString(part)
		if err != nil {
			t.Fatal("invalid OpenCode resume argv encoding")
		}
		argv = append(argv, string(value))
	}
	if want := []string{"/path with spaces/hergy", "__rex-opencode", "/state", "attempt", "ses_fixture"}; !slices.Equal(argv, want) {
		t.Fatal("OpenCode resume argv does not consist solely of the launcher and invocation identity")
	}
}

func TestRexOpenCodeEnvironmentIsPrivateAndForgetRemovesIt(t *testing.T) {
	dir, attempt := t.TempDir(), "attempt"
	t.Setenv(EnvRexResumeToken, "fictional-token")
	t.Setenv(EnvConfigContent, "fictional-inline-settings")
	t.Setenv(EnvRexGeneration, "generation")
	if err := PrepareRexOpenCode(dir, attempt); err != nil {
		t.Fatal(err)
	}
	path := openCodeAttemptDir(dir, attempt)
	root, err := openPrivateRexDir(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if err := saveOpenCodeEnv(root, strings.Join([]string{EnvRexResumeToken, EnvConfigContent, EnvRexGeneration}, ",")); err != nil {
		t.Fatal(err)
	}
	for path, mode := range map[string]fs.FileMode{
		filepath.Dir(path): 0o700, path: 0o700, filepath.Join(path, "env.json"): 0o600,
	} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != mode {
			t.Fatalf("mode %o, want %o", info.Mode().Perm(), mode)
		}
	}
	t.Setenv(EnvConfigContent, "")
	t.Setenv(EnvRexGeneration, "")
	t.Setenv(EnvRexResumeToken, "current-token")
	if err := restoreOpenCodeEnv(root); err != nil {
		t.Fatal(err)
	}
	if os.Getenv(EnvConfigContent) != "fictional-inline-settings" || os.Getenv(EnvRexGeneration) != "generation" {
		t.Fatal("OpenCode environment was not restored")
	}
	if os.Getenv(EnvRexResumeToken) != "current-token" {
		t.Fatal("the saved environment replaced the active terminal credential")
	}
	raw, err := root.ReadFile("env.json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), EnvRexResumeToken) || strings.Contains(string(raw), "fictional-token") {
		t.Fatal("OpenCode saved the terminal credential")
	}
	if err := Lookup(agentkind.FromProfile("opencode")).Forget(dir, attempt); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("closed OpenCode attempt kept its directory")
	}
}

func TestRexOpenCodeChildReportsWhileReadingItsOwnInput(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\nprintf '%s\\n' ses_fixture > \"$HERGY_OPENCODE_REPORTS\" || exit 98\nread -r line || exit 97\n[ \"$line\" = proceed ] || exit 96\nexit 23\n"
	if err := os.WriteFile(filepath.Join(dir, "opencode"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close(); _ = writer.Close() }()
	cmd := exec.Command(filepath.Join(dir, "opencode"), "--standalone")
	cmd.Stdin = reader
	var got string
	code, err := runOpenCodeChild(cmd, dir, "", func(id string) {
		got = id
		_, _ = writer.WriteString("proceed\n")
	})
	if err != nil || code != 23 || got != "ses_fixture" {
		t.Fatalf("child exit %d, report %q, error %v", code, got, err)
	}
}

func TestOpenCodeRexResumeRuleCoversPlan(t *testing.T) {
	checkRexResumePlan(t, agentkind.FromProfile("opencode"), []string{"--standalone"}, func(here Here) rexrules.Rule {
		return rexrules.Rule{
			Name: "hergy-opencode", Detect: true,
			Command: []rexrules.Word{
				rexrules.Literal(here.Bin), rexrules.Literal("__rex-opencode"), rexrules.Literal(here.StateDir),
				rexrules.Name(), rexrules.Name(),
			},
		}
	}, nil)
}
