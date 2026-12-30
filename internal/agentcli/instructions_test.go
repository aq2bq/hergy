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
		{"claude", instructions.File, nil},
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
				flag := slices.Index(program.Command, claudeAppendInstructionFile)
				if flag < 0 {
					t.Fatal("Claude did not receive an instruction file")
				}
				file := program.Command[flag+1]
				assertPrivateInstructions(t, file, body)
				if err := driver.Forget(dir, attempt); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(file); !os.IsNotExist(err) {
					t.Fatalf("Claude instruction file survived attempt cleanup: %v", err)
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
			if (resumed.Startup == body) != (tc.name == "claude" || tc.name == "codex") {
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

func TestCodexInstructionLimitCountsEscapedArgumentBytes(t *testing.T) {
	const limit = 65_536
	start := LaunchInput{Kind: agentkind.FromProfile("codex"), Cwd: t.TempDir(), Env: map[string]string{"CODEX_HOME": t.TempDir()}}
	driver := Lookup(start.Kind)
	atLimit := strings.Repeat("x", limit-len(codexInstructions.arguments("")[1]))
	for _, tc := range []struct {
		name     string
		body     string
		argBytes int
	}{
		{"at limit", atLimit, limit},
		{"one byte over", atLimit + "x", limit + 1},
		{"escape adds the extra byte", atLimit[1:] + `"`, limit + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := len(codexInstructions.arguments(tc.body)[1]); got != tc.argBytes {
				t.Fatalf("test argument is %d bytes, want %d", got, tc.argBytes)
			}
			delivery := driver.PlanInstructions(start, tc.body, "en")
			if tc.argBytes == limit {
				if delivery.Method != instructions.Argument {
					t.Fatalf("at limit: method %s, reason %s", delivery.Method, delivery.Reason)
				}
			} else if delivery.Method != instructions.Message || delivery.Startup != tc.body ||
				delivery.Reason != "codex_size" || delivery.Refresh != instructions.Resend {
				t.Fatalf("over limit: method %s, reason %s, refresh %s", delivery.Method, delivery.Reason, delivery.Refresh)
			}
		})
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
	if got := codexInstructionConflict(input); got != "" {
		t.Fatalf("unselected profile interfered: %q", got)
	}
	for _, args := range [][]string{{"-p", "selected"}, {"--profile=selected"}, {"-pselected"}} {
		input.Args = args
		if got := codexInstructionConflict(input); got != "codex_profile_conflict" {
			t.Fatalf("%v: missed the selected config: %q", args, got)
		}
	}
	writeConfig(filepath.Join(root, ".codex", "config.toml"), "developer_instructions = 'trusted project'\n")
	input.Args = nil
	if got := codexInstructionConflict(input); got != "codex_project_conflict" {
		t.Fatalf("missed the project config above cwd: %q", got)
	}
	input.Cwd, input.Args = t.TempDir(), []string{"--cd", cwd}
	if got := codexInstructionConflict(input); got != "codex_project_conflict" {
		t.Fatalf("missed --cd project config: %q", got)
	}
}

func TestCodexResumeReportOmitsOnlyTheInstructionArgument(t *testing.T) {
	body := strings.Repeat("日本語 \"quoted\" $value\n", 600)
	flags := []string{"-C", "/work", "-c", "notify=['command']", "--no-daemon"}
	profile := slices.Concat(flags[:2], codexInstructions.arguments(body), flags[2:])
	launch := slices.Concat([]string{"resume", "saved-id"}, profile)
	got := codexResumeFlags(launch)
	if !slices.Equal(got, flags) || len(launch) != len(profile)+2 {
		t.Fatalf("resume flags did not preserve the other arguments: %q", got)
	}
	if got := codexResumeFlags(slices.Concat([]string{"--"}, profile)); !slices.Equal(got, slices.Concat([]string{"--"}, profile)) {
		t.Fatal("arguments after the separator were changed")
	}
}
