package agentcli

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/agentmodel"
)

func TestProfileSettingsRoundTrip(t *testing.T) {
	tests := []struct {
		kind     string
		settings agentmodel.Settings
		args     []string
		env      map[string]string
	}{
		{"claude", agentmodel.Settings{Model: "opus", Effort: "high", Fast: agentmodel.FastOff},
			[]string{"--settings", `{"permissions":{"defaultMode":"plan"}}`, "--verbose"}, nil},
		{"codex", agentmodel.Settings{Model: "gpt-example", Effort: "xhigh", Fast: agentmodel.FastOn},
			[]string{"--no-alt-screen", "-c", "notify=[]", "--", "--model"}, nil},
		{"codex", agentmodel.Settings{Fast: agentmodel.FastOff}, nil, nil},
		{"agy", agentmodel.Settings{Model: "gemini-4-neon", Effort: "low"},
			[]string{"--mode", "plan"}, nil},
		{"opencode", agentmodel.Settings{Model: "example/reasoner"}, nil, map[string]string{
			EnvConfigContent: `{"providers":{}}`,
		}},
		{"opencode", agentmodel.Settings{Model: "example/reasoner", Effort: "high"},
			[]string{"--standalone"}, map[string]string{
				"KEEP": "value", EnvConfigContent: `{"providers":{"example":{"models":{"reasoner":{"settings":{"baseURL":"https://example.com"}}}}}}`,
			}},
	}
	for _, tt := range tests {
		t.Run(tt.kind+"/"+string(tt.settings.Model), func(t *testing.T) {
			driver := Lookup(agentkind.FromProfile(tt.kind))
			args, env, err := driver.ExpandProfileSettings(tt.settings, tt.args, tt.env)
			if err != nil {
				t.Fatal(err)
			}
			legacy := driver.ReadProfileSettings(tt.settings, args, env)
			if legacy.Settings != tt.settings || !slices.Equal(legacy.Args, tt.args) || !maps.Equal(legacy.Env, tt.env) {
				t.Errorf("read %+v, want settings %+v, args %q, env %q", legacy, tt.settings, tt.args, tt.env)
			}
		})
	}
}

func TestProfileSettingsValidation(t *testing.T) {
	tests := []struct {
		kind     string
		settings agentmodel.Settings
		args     []string
		env      map[string]string
		field    string
	}{
		{"codex", agentmodel.Settings{Model: "new"}, []string{"--model=old"}, nil, "model"},
		{"codex", agentmodel.Settings{Fast: agentmodel.FastOff}, []string{"--config", "service_tier=fast"}, nil, "fast"},
		{"agy", agentmodel.Settings{Model: "gemini-4-neon-high", Effort: "low"}, nil, nil, "effort"},
		{"opencode", agentmodel.Settings{Effort: "high"}, nil, nil, "effort"},
		{"opencode", agentmodel.Settings{Model: "example/model", Effort: "low"}, nil, map[string]string{
			EnvConfigContent: `{"providers":{"example":{"models":{"model":{"settings":{"reasoningEffort":"high"}}}}}}`,
		}, "effort"},
		{"gemini", agentmodel.Settings{Model: "new"}, nil, nil, "model"},
	}
	for _, tt := range tests {
		t.Run(tt.kind+"/"+tt.field, func(t *testing.T) {
			driver := Lookup(agentkind.FromProfile(tt.kind))
			problems := driver.ProfileSettingsProblems(tt.settings, tt.args, tt.env)
			if len(problems) != 1 || problems[0].Field != tt.field {
				t.Errorf("problems = %+v, want %s", problems, tt.field)
			}
		})
	}
}

func TestClaudeProfileFastSharesSettingsWithStopHook(t *testing.T) {
	kind := agentkind.FromProfile("claude")
	driver := Lookup(kind)
	here := Here{Bin: "hergy", StateDir: t.TempDir()}
	settings := agentmodel.Settings{Model: "opus", Fast: agentmodel.FastOn}
	args, _, err := driver.ExpandProfileSettings(settings, []string{
		"--settings", `{"permissions":{"defaultMode":"plan"},"hooks":{"Stop":[{"matcher":"custom","hooks":[{"type":"command","command":"existing"}]}]}}`,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	start := LaunchInput{Kind: kind, Args: args, Short: "builder"}
	start.Signal = Wire(start, "team", here)
	cmd := claudeRexCommand(here, Invocation{Member: start, Generation: "run", Attempt: "attempt"})
	index := slices.Index(cmd, "--settings")
	if index < 0 || slices.Contains(cmd[index+1:], "--settings") {
		t.Fatalf("expected one --settings, got %q", cmd)
	}
	var effective struct {
		FastMode    bool                         `json:"fastMode"`
		Permissions map[string]string            `json:"permissions"`
		Hooks       map[string][]claudeHookGroup `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(cmd[index+1]), &effective); err != nil {
		t.Fatal(err)
	}
	stop := effective.Hooks["Stop"]
	if !effective.FastMode || effective.Permissions["defaultMode"] != "plan" || len(stop) != 2 || stop[0].Hooks[0].Command != "existing" {
		t.Fatalf("unexpected settings: %s", cmd[index+1])
	}
	if command := stop[1].Hooks[0].Command; command == "" || command == "existing" {
		t.Fatalf("missing hergy stop hook: %s", cmd[index+1])
	}
}

func TestLegacySettingsThatWouldChangeTheRequestStayInCLIOptions(t *testing.T) {
	cases := []struct {
		kind string
		args []string
		env  map[string]string
	}{
		{"codex", []string{"-c", "features.fast_mode=true"}, nil},
		{"codex", []string{"-c", "service_tier=fast"}, nil},
		{"codex", []string{"-c", "service_tier=fast", "-c", "features.fast_mode=false"}, nil},
		{"claude", []string{"--settings", "settings.json"}, nil},
		{"opencode", []string{"mini", "--model", "example/model#high"}, nil},
		{"agy", []string{"--settings", `{"model":"gemini-4-neon-high"}`}, nil},
	}
	for _, tt := range cases {
		t.Run(tt.kind+"/"+strings.Join(tt.args, " "), func(t *testing.T) {
			driver := Lookup(agentkind.FromProfile(tt.kind))
			read := driver.ReadProfileSettings(agentmodel.Settings{}, tt.args, tt.env)
			if read.Settings != (agentmodel.Settings{}) || !slices.Equal(read.Args, tt.args) || !maps.Equal(read.Env, tt.env) {
				t.Fatalf("unexpected migration: %+v", read)
			}
		})
	}
}

func TestClaudeFastRefusesASettingsPath(t *testing.T) {
	driver := Lookup(agentkind.FromProfile("claude"))
	problems := driver.ProfileSettingsProblems(agentmodel.Settings{Fast: agentmodel.FastOn}, []string{"--settings", "settings.json"}, nil)
	if len(problems) != 1 || problems[0].Key != "profile.fast-needs-inline-settings" {
		t.Fatalf("problems = %+v", problems)
	}
}

func TestClaudeHooksAreAddedToLegacyInlineSettings(t *testing.T) {
	start := LaunchInput{Kind: agentkind.FromProfile("claude"), Args: []string{"--settings", `{"permissions":{"defaultMode":"plan"}}`}, Short: "lead"}
	here := Here{Bin: "hergy", StateDir: "/state"}
	start.Signal = Wire(start, "team", here)
	argv := claudeRexCommand(here, Invocation{Member: start})
	if len(argv) != 3 || !strings.Contains(argv[2], "turn-done") || !strings.Contains(argv[2], "defaultMode") {
		t.Fatalf("Claude command = %q", argv)
	}
}

func TestEmptyLegacyOptionsStillConflictWithDedicatedSettings(t *testing.T) {
	model := agentmodel.Settings{Model: "example/model"}
	effort := agentmodel.Settings{Effort: "high"}
	fast := agentmodel.Settings{Fast: agentmodel.FastOn}
	openCodeEffort := agentmodel.Settings{Model: "example/model", Effort: "high"}
	cases := []struct {
		kind     string
		field    string
		settings agentmodel.Settings
		args     []string
		env      map[string]string
	}{
		{"claude", "model", model, []string{"--model", ""}, nil},
		{"claude", "model", model, []string{"--model"}, nil},
		{"claude", "effort", effort, []string{"--effort="}, nil},
		{"claude", "fast", fast, []string{"--settings", `{"fastMode":""}`}, nil},
		{"codex", "model", model, []string{"--model", ""}, nil},
		{"codex", "model", model, []string{"-m="}, nil},
		{"codex", "effort", effort, []string{"--config", `model_reasoning_effort=""`}, nil},
		{"codex", "fast", fast, []string{"-c", "service_tier="}, nil},
		{"agy", "model", model, []string{"--model="}, nil},
		{"agy", "effort", effort, []string{"--effort", ""}, nil},
		{"opencode", "model", model, []string{"--model", ""}, nil},
		{"opencode", "model", model, nil, map[string]string{EnvConfigContent: `{"model":""}`}},
		{"opencode", "effort", openCodeEffort, nil, map[string]string{
			EnvConfigContent: `{"providers":{"example":{"models":{"model":{"settings":{"reasoningEffort":""}}}}}}`,
		}},
	}
	for _, tt := range cases {
		t.Run(tt.kind+"/"+tt.field, func(t *testing.T) {
			driver := Lookup(agentkind.FromProfile(tt.kind))
			problems := driver.ProfileSettingsProblems(tt.settings, tt.args, tt.env)
			if len(problems) != 1 || problems[0].Field != tt.field || problems[0].Key != "profile.model-duplicate" {
				t.Errorf("problems = %+v, want duplicate %s", problems, tt.field)
			}
			if _, _, err := driver.ExpandProfileSettings(tt.settings, tt.args, tt.env); err == nil {
				t.Error("expansion accepted a conflicting option")
			}
			read := driver.ReadProfileSettings(tt.settings, tt.args, tt.env)
			if !slices.Equal(read.Args, tt.args) || !maps.Equal(read.Env, tt.env) {
				t.Errorf("legacy inputs = %q %v, want %q %v", read.Args, read.Env, tt.args, tt.env)
			}
		})
	}
}

func TestReadProfileSettingsFindsLegacyOptions(t *testing.T) {
	tests := []struct {
		name   string
		kind   string
		values agentmodel.Settings
		args   []string
		env    map[string]string
		want   bool
	}{
		{name: "Codex short model", kind: "codex", args: []string{"-m", "example"}, want: true},
		{name: "Codex effort override", kind: "codex", args: []string{"-c", "model_reasoning_effort=high"}, want: true},
		{name: "Codex fast override", kind: "codex", args: []string{"-c", "service_tier=fast", "--enable", "fast_mode"}, want: true},
		{name: "Codex tier without feature", kind: "codex", args: []string{"-c", "service_tier=fast"}},
		{name: "Claude effort flag", kind: "claude", args: []string{"--effort=high"}, want: true},
		{name: "Claude inline fast off", kind: "claude", args: []string{"--settings", `{"fastMode":false}`}, want: true},
		{name: "Claude positional text", kind: "claude", args: []string{"--", "--model"}},
		{name: "OpenCode model flag", kind: "opencode", args: []string{"--model=example/model"}, want: true},
		{
			name: "OpenCode inline model", kind: "opencode",
			env: map[string]string{EnvConfigContent: `{"model":"example/model"}`}, want: true,
		},
		{
			name: "OpenCode inline effort for dedicated model", kind: "opencode",
			values: agentmodel.Settings{Model: "example/model"},
			env:    map[string]string{EnvConfigContent: `{"providers":{"example":{"models":{"model":{"settings":{"reasoningEffort":"high"}}}}}}`},
			want:   true,
		},
		{
			name: "OpenCode unrelated extras", kind: "opencode",
			values: agentmodel.Settings{Model: "example/model", Effort: "high"},
			args:   []string{"--standalone"},
			env:    map[string]string{EnvConfigContent: `{"theme":"dark"}`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			driver := Lookup(agentkind.FromProfile(tt.kind))
			if got := driver.ReadProfileSettings(tt.values, tt.args, tt.env).HasOptions; got != tt.want {
				t.Errorf("ReadProfileSettings().HasOptions = %t, want %t", got, tt.want)
			}
		})
	}
}
