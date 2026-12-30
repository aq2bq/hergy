package agentcli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/instructions"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/statefile"
	"github.com/pelletier/go-toml/v2"
)

func TestMemberInstructionsReachEachDriver(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	temp := t.TempDir()
	t.Setenv("XDG_STATE_HOME", temp)
	t.Setenv("CODEX_HOME", temp)
	body := strings.Repeat("日本語 'quote' \"quote\" \\ $value\n", 480)
	if len(body) < 12_000 {
		t.Fatal("fixture is shorter than 12 KB")
	}
	dir, err := statefile.DefaultDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		method instructions.Method
		args   []string
	}{
		{"claude", instructions.Argument, nil},
		{"codex", instructions.Argument, nil},
		{"agy", instructions.File, nil},
		{"opencode", instructions.File, []string{"--standalone"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := LaunchInput{Kind: agentkind.FromProfile(tc.name), Args: tc.args}
			driver := Lookup(start.Kind)
			env := map[string]string{EnvConfigContent: `{"instructions":["keep.md"],"model":"keep/model"}`}
			start.Env = env
			delivery := driver.PlanInstructions(start, body, "ja")
			if delivery.Method != tc.method || delivery.Body != body || !strings.Contains(delivery.Startup, "次の伝言") {
				t.Fatalf("unexpected delivery: method %s, startup %q, reason %s", delivery.Method, delivery.Startup, delivery.Reason)
			}
			start.Instructions = &delivery
			const attempt = "attempt"
			program, err := driver.Plan(Invocation{Member: start, Attempt: attempt, Env: env})
			if err != nil {
				t.Fatal(err)
			}
			switch tc.name {
			case "claude":
				flag := slices.Index(program.Command, claudeAppendInstructions)
				if flag < 0 || program.Command[flag+1] != body {
					t.Fatal("Claude did not receive the exact body")
				}
			case "codex":
				index := slices.IndexFunc(program.Command, func(arg string) bool {
					return strings.HasPrefix(arg, codexInstructionKey+"=")
				})
				var config struct {
					Body string `toml:"developer_instructions"`
				}
				if index < 1 || program.Command[index-1] != "-c" || toml.Unmarshal([]byte(program.Command[index]), &config) != nil || config.Body != body {
					t.Fatal("Codex did not receive the exact body")
				}
			case "agy":
				assertPrivateInstructions(t, filepath.Join(agyAttemptDir(dir, attempt), "workspace", "AGENTS.md"), body)
			case "opencode":
				var config struct {
					Instructions []string `json:"instructions"`
					Model        string   `json:"model"`
				}
				want := filepath.Join(openCodeAttemptDir(dir, attempt), "instructions.md")
				if err := json.Unmarshal([]byte(env[EnvConfigContent]), &config); err != nil || config.Model != "keep/model" ||
					!slices.Equal(config.Instructions, []string{"keep.md", want}) || !filepath.IsAbs(want) {
					t.Fatalf("OpenCode config %v: %v", config, err)
				}
				assertPrivateInstructions(t, want, body)
			}
			start.ResumeArgs = []string{"resume", "conversation"}
			resumed := driver.PlanInstructions(start, body, "en")
			if (resumed.Startup == body) != (tc.method == instructions.Argument) {
				t.Fatalf("resumed %s chose the wrong startup body", tc.name)
			}
		})
	}
}

func assertPrivateInstructions(t *testing.T, path, body string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != body {
		t.Fatalf("%s: wrong instruction body: %v", path, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("%s: expected a private instruction file: %v, %v", path, info, err)
	}
}

func TestMemberInstructionsFallbackKeepsFullMessage(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", dir)
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("# a comment\n\"developer_instructions\" = '''keep it'''\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		args   []string
		body   string
		reason string
	}{
		{"claude", []string{"--append-system-prompt-file=keep.md"}, "full", "argument_conflict"},
		{"codex", []string{"--config", "developer_instructions='keep'"}, "full", "argument_conflict"},
		{"codex", nil, "full", "codex_config_conflict"},
		{"agy", nil, strings.Repeat("字", 8_001), "agy_size"},
		{"opencode", nil, "full", "standalone_required"},
		{"other", nil, "full", "unsupported"},
	} {
		t.Run(tc.name+"/"+tc.reason, func(t *testing.T) {
			start := LaunchInput{Kind: agentkind.FromProfile(tc.name), Args: tc.args}
			delivery := Lookup(start.Kind).PlanInstructions(start, tc.body, "en")
			if delivery.Method != instructions.Message || delivery.Startup != tc.body || delivery.Reason != tc.reason || delivery.Refresh != instructions.Resend {
				t.Fatalf("unexpected fallback: method %s, reason %s, refresh %s", delivery.Method, delivery.Reason, delivery.Refresh)
			}
		})
	}
	start := LaunchInput{Kind: agentkind.FromProfile("agy")}
	atLimit := strings.Repeat("字", 8_000)
	if delivery := Lookup(start.Kind).PlanInstructions(start, atLimit, "en"); delivery.Method != instructions.File {
		t.Fatalf("agy rejected the 24,000-byte limit: %s", delivery.Reason)
	}
}

func TestCodexInstructionConflictUsesSelectedProfileAndProject(t *testing.T) {
	home := t.TempDir()
	root := t.TempDir()
	cwd := filepath.Join(root, "subdir")
	for _, path := range []string{filepath.Join(root, ".git"), filepath.Join(root, ".codex"), cwd} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CODEX_HOME", home)
	writeConfig := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeConfig(filepath.Join(home, "config.toml"), "[profiles.old]\ndeveloper_instructions = 'legacy'\n")
	writeConfig(filepath.Join(home, "selected.config.toml"), "developer_instructions = 'profile'\n")
	input := LaunchInput{Cwd: cwd}
	if got := codexInstructionConflict(input, ""); got != "" {
		t.Fatalf("unselected profile interfered: %q", got)
	}
	for _, args := range [][]string{{"-p", "selected"}, {"--profile=selected"}, {"-pselected"}} {
		input.Args = args
		if got := codexInstructionConflict(input, ""); got != "codex_profile_conflict" {
			t.Fatalf("%v: missed the selected config: %q", args, got)
		}
	}
	writeConfig(filepath.Join(root, ".codex", "config.toml"), "developer_instructions = 'trusted project'\n")
	input.Args = nil
	if got := codexInstructionConflict(input, ""); got != "codex_project_conflict" {
		t.Fatalf("missed the project config above cwd: %q", got)
	}
	input.Cwd, input.Args = t.TempDir(), []string{"--cd", cwd}
	if got := codexInstructionConflict(input, ""); got != "codex_project_conflict" {
		t.Fatalf("missed --cd project config: %q", got)
	}
}
