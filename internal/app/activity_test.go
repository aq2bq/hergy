package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/agentcli"

	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/settings/environment"

	"github.com/aq2bq/hergy/internal/i18n"
	// activityNow is the clock the tests read the screen at: a fixed moment, so
	// every length and every time is one a test can write down.
	// inJapanese reads the screen in Japanese: the words this screen writes are the
	// ones the fixture and the spec spell out (3 V1). The language is put back, so a
	// test in this package that reads something else is not left reading Japanese.
	// useJapanese loads the locales and reads in Japanese from here on. Every command
	// picks the language again when it runs (app.go), so a test that runs one asks
	// for Japanese again afterwards.
)

var activityNow = time.Date(2026, 10, 21, 13, 52, 0, 0, time.Local)

func inJapanese(t *testing.T) {
	t.Helper()
	useJapanese(t)
	t.Cleanup(func() {
		if err := i18n.Use(i18n.Fallback); err != nil {
			t.Error(err)
		}
	})
}

func useJapanese(t *testing.T) {
	t.Helper()
	initLocales(t)
	if err := i18n.Use("ja"); err != nil {
		t.Fatal(err)
	}
}

// calls is every call a fake was given, and empty when the fake was never called
// (a script that is never run writes no log).
func calls(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ""
		}
		t.Fatal(err)
	}
	return string(data)
}

// activityFixture is the project, Rex observations and the fake gy.
type activityFixture struct {
	*fixture
}

// newActivityFixture writes the project and both fakes, and the running teams'
// records, and points the reader at them.
func newActivityFixture(t *testing.T) *activityFixture {
	t.Helper()
	f := newFixture(t)
	mustRun(t, "new", "core")

	inJapanese(t)

	writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "core", "team.yaml"), "version: 1\n"+
		"description: 注文 API を作り直す\n"+
		"members:\n"+
		"  - name: lead\n    role: lead\n    profile: fast\n"+
		"  - name: impl-a\n    role: builder\n    profile: fast\n"+
		"workers:\n"+
		"  - from: lead\n    purpose: 依存の更新\n    profile: fast\n"+
		"turns:\n"+
		"  - human -> lead\n"+
		"  - lead -> human\n"+
		"  - lead -> impl-a\n"+
		"  - impl-a -> lead\n")
	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"), profilesYAML("--fast", "--slow"))

	writeFile(t, filepath.Join(f.proj, "gy.toml"), "# the fixture's marker\n")

	return &activityFixture{fixture: f}
}

func (f *activityFixture) reader(t *testing.T) *activityRead {
	t.Helper()
	env, err := environment.NewEnv(agentcli.ProfileRules{})
	if err != nil {
		t.Fatal(err)
	}
	read := NewReader(ReaderInput{Env: env, Context: t.Context(), Now: func() time.Time { return activityNow }})
	t.Cleanup(read.Close)
	return read
}

func TestAskingLineKeepsOnlyOneUsefulLine(t *testing.T) {
	for _, tc := range []struct{ name, text, want string }{
		{"question", "●  続けてもよいですか？\nほかの行", "続けてもよいですか？"},
		{"fallback", "\n最初の行\n次の行\n", "最初の行"},
		{"empty", " \n \n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := display.AskingLine(tc.text); got != tc.want {
				t.Errorf("display.AskingLine(%q) = %q, want %q", tc.text, got, tc.want)
			}
		})
	}
}

func TestPermissionQuestion(t *testing.T) {
	quoted := `Bash command
rm -rf /data && \
 echo "bash command finished"
1. Yes
3. No`

	command := "Would you like to run the following command?\n$ psql staging -f migration.sql\n1. Yes\n3. No"
	for _, tt := range []struct{ name, text, want string }{
		{"history", strings.Repeat("old log\n", 40) + command, command},
		{"multiple headings", command + "\nold output\n" + command, ""},
		{"trailing", command + "\nprivate unrelated text", ""},
		{"unknown", "private terminal history", ""},
		{"only heading is in heredoc", "Unknown approval format\nrm -rf /data && cat <<EOF\nBash command\nEOF\n1. Yes\n3. No", ""},
		{"old prompt before unsupported edit", command + "\nDo you want to edit main.go?\n1. Yes\n3. No", ""},
		{"old two choices before edit", "Bash command\n$ ls\n1. Yes\n2. No\nold output\nEdit main.go?\n1. Yes\n3. No", ""},
		{"choices in heredoc", "Bash command\ncat <<EOF\n1. Yes\n3. No\nEOF\nrm -rf /data\n1. Yes\n3. No", ""},
		{"heading in heredoc", "Would you like to run the following command?\nrm -rf /data && cat <<EOF\nBash command\nEOF\n1. Yes\n3. No", ""},
		{"no end", "Bash command\nrm -rf /data\n1. Yes", ""},
		{"history contains heading words", "bash command で確認しました\nAPI_TOKEN=abc123\n" + command, command},
		{"unrecognized prompt after history", "bash command で確認しました\nAPI_TOKEN=abc123\nApprove execution?\n1. Yes\n3. No", ""},
		{"quoted heading in command", quoted, quoted},
		{"comment resembles option", "Bash command\n# step 3. normalize\nrm -rf /data\n1. Yes\n3. No", "Bash command\n# step 3. normalize\nrm -rf /data\n1. Yes\n3. No"},
		{"oversized", "Bash command\n" + strings.Repeat("long\n", 30), ""},
		{"claude", "history\nBash command\n  git status\nDo you want to proceed?\n1. Yes\n3. No", "Bash command\n  git status\nDo you want to proceed?\n1. Yes\n3. No"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := display.PermissionQuestion(tt.text); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}
