package options

import (
	"reflect"
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
)

func TestParseKeepsTheCommandLineAsTyped(t *testing.T) {
	argv := []string{"up", "demo", "--as", "alpha", "--lang", "ja"}
	input, err := Parse(argv)
	if err != nil {
		t.Fatal(err)
	}
	opts := input.(*Up)
	if !slices.Equal(opts.Argv, argv) {
		t.Fatalf("Argv = %v, want %v", opts.Argv, argv)
	}
	// A message names the command as it was typed, so a later change to the
	// caller's slice must not change it.
	argv[1] = "changed"
	if opts.Argv[1] != "demo" {
		t.Fatalf("Argv shares the caller's slice: %v", opts.Argv)
	}
}

func TestParse(t *testing.T) {
	tests := []struct {
		name    string
		argv    []string
		input   Command
		dry     bool
		json    bool
		ai      bool
		noOpen  bool
		wantErr bool
	}{
		{name: "no arguments prints usage", input: &Help{}},
		{name: "unknown command", argv: []string{"frobnicate"}, wantErr: true},
		{name: "unknown flag", argv: []string{"up", "--frobnicate"}, wantErr: true},
		{name: "unknown flag with a value", argv: []string{"up", "--frobnicate=1"}, wantErr: true},
		{name: "a flag that belongs to another command", argv: []string{"down", "--all"}, wantErr: true},
		{name: "version word", argv: []string{"version"}, input: &Version{}},
		{name: "version flag", argv: []string{"--version"}, input: &Version{}},
		{name: "up with dry", argv: []string{"up", "--dry"}, input: &Up{}, dry: true},
		{name: "ls", argv: []string{"ls"}, input: &Ls{}},
		{name: "up with --as", argv: []string{"up", "demo", "--as", "alpha"}, input: &Up{}},
		{name: "--as is not allowed on down", argv: []string{"down", "alpha", "--as", "a"}, wantErr: true},
		{name: "--as is not allowed on status", argv: []string{"status", "alpha", "--as", "a"}, wantErr: true},
		{name: "--as is not allowed on refresh", argv: []string{"refresh", "lead", "--as", "a"}, wantErr: true},
		{name: "--as is not allowed on reprompt", argv: []string{"reprompt", "lead", "--as", "a"}, wantErr: true},
		{name: "--as is not allowed on hire", argv: []string{"hire", "w", "--as", "a"}, wantErr: true},
		{name: "status", argv: []string{"status"}, input: &Status{}},
		{name: "status with a team", argv: []string{"status", "demo"}, input: &Status{}},
		{name: "status rejects --dry", argv: []string{"status", "--dry"}, wantErr: true},
		{name: "status takes --json", argv: []string{"status", "--json"}, input: &Status{}, json: true},
		{name: "status takes at most one team", argv: []string{"status", "a", "b"}, wantErr: true},
		{name: "focus", argv: []string{"focus", "lead"}, input: &Focus{}},
		{name: "focus needs a member", argv: []string{"focus"}, wantErr: true},
		{name: "focus takes one member", argv: []string{"focus", "a", "b"}, wantErr: true},
		{name: "nudge with no text", argv: []string{"nudge", "lead"}, input: &Nudge{}},
		{name: "nudge with text", argv: []string{"nudge", "lead", "carry on"}, input: &Nudge{}},
		{name: "nudge needs a member", argv: []string{"nudge"}, wantErr: true},
		{name: "stop", argv: []string{"stop", "lead"}, input: &Stop{}},
		{name: "stop takes one member", argv: []string{"stop", "a", "b"}, wantErr: true},
		{name: "tell with text", argv: []string{"tell", "lead", "hi"}, input: &Tell{}},
		{name: "tell without text parses; the command refuses it unless the target is the human", argv: []string{"tell", "lead"}, input: &Tell{}},
		{name: "tell to the human needs no text", argv: []string{"tell", "人間"}, input: &Tell{}},
		{name: "tell takes at most a member and a text", argv: []string{"tell", "lead", "hi", "more"}, wantErr: true},
		{name: "tell takes --from", argv: []string{"tell", "lead", "hi", "--from", "dev"}, input: &Tell{}},
		{name: "--as name is checked by the start operation", argv: []string{"up", "--as", "Alpha"}, input: &Up{}},
		{name: "--as is not allowed on ls", argv: []string{"ls", "--as", "alpha"}, wantErr: true},
		{name: "cheat", argv: []string{"cheat"}, input: &Cheat{}},
		{name: "cheat --ai", argv: []string{"cheat", "--ai"}, input: &Cheat{}, ai: true},
		{name: "cheat --lang", argv: []string{"cheat", "--lang", "ja"}, input: &Cheat{}},
		{name: "cheat rejects --dry", argv: []string{"cheat", "--dry"}, wantErr: true},
		{name: "cheat rejects --json", argv: []string{"cheat", "--json"}, wantErr: true},
		{name: "cheat takes no positional arguments", argv: []string{"cheat", "extra"}, wantErr: true},
		{name: "hire with a purpose, a task and no profile", argv: []string{"hire", "w", "--purpose", "x", "--task", "t"}, input: &Hire{}},
		{name: "hire without a purpose", argv: []string{"hire", "w", "--task", "t"}, wantErr: true},
		{name: "hire without a task", argv: []string{"hire", "w", "--purpose", "x"}, wantErr: true},
		{name: "serve", argv: []string{"serve"}, input: &Serve{}},
		{name: "serve takes no positional arguments", argv: []string{"serve", "demo"}, wantErr: true},
		{name: "serve rejects --dry", argv: []string{"serve", "--dry"}, wantErr: true},
		{name: "serve rejects --global", argv: []string{"serve", "--global"}, wantErr: true},
		{name: "serve --port", argv: []string{"serve", "--port", "9000"}, input: &Serve{}},
		{name: "--port is not allowed on up", argv: []string{"up", "--port", "9000"}, wantErr: true},
		{name: "serve --port must be a number", argv: []string{"serve", "--port", "nine"}, wantErr: true},
		{name: "serve --port is at most 65535", argv: []string{"serve", "--port", "65536"}, wantErr: true},
		{name: "serve --port is at least 0", argv: []string{"serve", "--port", "-1"}, wantErr: true},
		{name: "serve --no-open", argv: []string{"serve", "--no-open"}, input: &Serve{}, noOpen: true},
		{name: "serve opens by default", argv: []string{"serve"}, input: &Serve{}},
		{name: "--no-open is not allowed on up", argv: []string{"up", "--no-open"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(tt.argv)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("Parse(%v) = %+v, want an error", tt.argv, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse(%v): %v", tt.argv, err)
			}
			if reflect.TypeOf(got) != reflect.TypeOf(tt.input) {
				t.Fatalf("Parse(%v) = %T, want %T", tt.argv, got, tt.input)
			}
			value := reflect.ValueOf(got).Elem()
			for name, want := range map[string]bool{"Dry": tt.dry, "JSON": tt.json, "AI": tt.ai, "NoOpen": tt.noOpen} {
				field := value.FieldByName(name)
				if actual := field.IsValid() && field.Bool(); actual != want {
					t.Errorf("Parse(%v).%s = %v, want %v", tt.argv, name, actual, want)
				}
			}
		})
	}
}

// TestServePortDefaults: without --port hergy serve listens on DefaultPort, and
// 0 is the way to ask the operating system for a free one.
func TestServePortDefaults(t *testing.T) {
	got, err := Parse([]string{"serve"})
	if err != nil {
		t.Fatal(err)
	}
	if got.(*Serve).Port != DefaultPort {
		t.Errorf("hergy serve defaults to port %d, want %d", got.(*Serve).Port, DefaultPort)
	}
	got, err = Parse([]string{"serve", "--port", "0"})
	if err != nil {
		t.Fatal(err)
	}
	if got.(*Serve).Port != 0 {
		t.Errorf("hergy serve --port 0 gives port %d, want 0", got.(*Serve).Port)
	}
}

func TestParsePreservesErrorPriority(t *testing.T) {
	useLanguage(t, "en")
	for _, tc := range []struct {
		argv []string
		key  string
		args []any
	}{
		{[]string{"up", "demo", "extra", "--port", "bad", "--help"}, "error.port_not_int", []any{"bad"}},
		{[]string{"up", "demo", "extra", "--port", "12"}, "error.too_many_args", []any{[]string{"demo", "extra"}}},
		{[]string{"up", "demo", "--port", "65536"}, "error.flag_not_allowed", []any{"port", "up"}},
		{[]string{"up", "demo", "--timeout", "1", "--json"}, "error.timeout_range", []any{minTimeoutMS, maxTimeoutMS}},
		{[]string{"up", "demo", "--json"}, "error.json_needs_dry", nil},
	} {
		if _, err := Parse(tc.argv); err == nil || err.Error() != i18n.Tf(tc.key, tc.args...) {
			t.Errorf("Parse(%v) = %v, want %s", tc.argv, err, i18n.Tf(tc.key, tc.args...))
		}
	}
	if command, err := Parse([]string{"up", "demo", "--timeout", "1", "--help"}); err != nil || reflect.TypeOf(command) != reflect.TypeFor[*Help]() {
		t.Errorf("--help did not precede timeout range validation: %v, %v", command, err)
	}
}

// Parse reads argv without choosing a language.
func Parse(argv []string) (Command, error) { return Read(argv).Command() }
