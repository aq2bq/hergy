package options

import (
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
		kind    Kind
		dry     bool
		json    bool
		ai      bool
		noOpen  bool
		wantErr bool
	}{
		{name: "no arguments prints usage", kind: KindHelp},
		{name: "unknown command", argv: []string{"frobnicate"}, wantErr: true},
		{name: "unknown flag", argv: []string{"up", "--frobnicate"}, wantErr: true},
		{name: "unknown flag with a value", argv: []string{"up", "--frobnicate=1"}, wantErr: true},
		{name: "a flag that belongs to another command", argv: []string{"down", "--all"}, wantErr: true},
		{name: "version word", argv: []string{"version"}, kind: KindVersion},
		{name: "version flag", argv: []string{"--version"}, kind: KindVersion},
		{name: "up with dry", argv: []string{"up", "--dry"}, kind: KindUp, dry: true},
		{name: "ls", argv: []string{"ls"}, kind: KindLs},
		{name: "up with --as", argv: []string{"up", "demo", "--as", "alpha"}, kind: KindUp},
		{name: "--as is not allowed on down", argv: []string{"down", "alpha", "--as", "a"}, wantErr: true},
		{name: "--as is not allowed on status", argv: []string{"status", "alpha", "--as", "a"}, wantErr: true},
		{name: "--as is not allowed on refresh", argv: []string{"refresh", "lead", "--as", "a"}, wantErr: true},
		{name: "--as is not allowed on reprompt", argv: []string{"reprompt", "lead", "--as", "a"}, wantErr: true},
		{name: "--as is not allowed on hire", argv: []string{"hire", "w", "--as", "a"}, wantErr: true},
		{name: "status", argv: []string{"status"}, kind: KindStatus},
		{name: "status with a team", argv: []string{"status", "demo"}, kind: KindStatus},
		{name: "status rejects --dry", argv: []string{"status", "--dry"}, wantErr: true},
		{name: "status takes --json", argv: []string{"status", "--json"}, kind: KindStatus, json: true},
		{name: "status takes at most one team", argv: []string{"status", "a", "b"}, wantErr: true},
		{name: "focus", argv: []string{"focus", "lead"}, kind: KindFocus},
		{name: "focus needs a member", argv: []string{"focus"}, wantErr: true},
		{name: "focus takes one member", argv: []string{"focus", "a", "b"}, wantErr: true},
		{name: "nudge with no text", argv: []string{"nudge", "lead"}, kind: KindNudge},
		{name: "nudge with text", argv: []string{"nudge", "lead", "carry on"}, kind: KindNudge},
		{name: "nudge needs a member", argv: []string{"nudge"}, wantErr: true},
		{name: "stop", argv: []string{"stop", "lead"}, kind: KindStop},
		{name: "stop takes one member", argv: []string{"stop", "a", "b"}, wantErr: true},
		{name: "tell with text", argv: []string{"tell", "lead", "hi"}, kind: KindTell},
		{name: "tell without text parses; the command refuses it unless the target is the human", argv: []string{"tell", "lead"}, kind: KindTell},
		{name: "tell to the human needs no text", argv: []string{"tell", "人間"}, kind: KindTell},
		{name: "tell takes at most a member and a text", argv: []string{"tell", "lead", "hi", "more"}, wantErr: true},
		{name: "tell takes --from", argv: []string{"tell", "lead", "hi", "--from", "dev"}, kind: KindTell},
		{name: "--as name is checked by the start operation", argv: []string{"up", "--as", "Alpha"}},
		{name: "--as is not allowed on ls", argv: []string{"ls", "--as", "alpha"}, wantErr: true},
		{name: "cheat", argv: []string{"cheat"}, kind: KindCheat},
		{name: "cheat --ai", argv: []string{"cheat", "--ai"}, kind: KindCheat, ai: true},
		{name: "cheat --lang", argv: []string{"cheat", "--lang", "ja"}, kind: KindCheat},
		{name: "cheat rejects --dry", argv: []string{"cheat", "--dry"}, wantErr: true},
		{name: "cheat rejects --json", argv: []string{"cheat", "--json"}, wantErr: true},
		{name: "cheat takes no positional arguments", argv: []string{"cheat", "extra"}, wantErr: true},
		{name: "hire with a purpose, a task and no profile", argv: []string{"hire", "w", "--purpose", "x", "--task", "t"}, kind: KindHire},
		{name: "hire without a purpose", argv: []string{"hire", "w", "--task", "t"}, wantErr: true},
		{name: "hire without a task", argv: []string{"hire", "w", "--purpose", "x"}, wantErr: true},
		{name: "serve", argv: []string{"serve"}, kind: KindServe},
		{name: "serve takes no positional arguments", argv: []string{"serve", "demo"}, wantErr: true},
		{name: "serve rejects --dry", argv: []string{"serve", "--dry"}, wantErr: true},
		{name: "serve rejects --global", argv: []string{"serve", "--global"}, wantErr: true},
		{name: "serve --port", argv: []string{"serve", "--port", "9000"}, kind: KindServe},
		{name: "--port is not allowed on up", argv: []string{"up", "--port", "9000"}, wantErr: true},
		{name: "serve --port must be a number", argv: []string{"serve", "--port", "nine"}, wantErr: true},
		{name: "serve --port is at most 65535", argv: []string{"serve", "--port", "65536"}, wantErr: true},
		{name: "serve --port is at least 0", argv: []string{"serve", "--port", "-1"}, wantErr: true},
		{name: "serve --no-open", argv: []string{"serve", "--no-open"}, kind: KindServe, noOpen: true},
		{name: "serve opens by default", argv: []string{"serve"}, kind: KindServe},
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
			if got.kind() != tt.kind {
				t.Fatalf("Parse(%v).Kind = %d, want %d", tt.argv, got.kind(), tt.kind)
			}
			var dry, json, ai, noOpen bool
			switch input := got.(type) {
			case *Up:
				dry, json = input.Dry, input.JSON
			case *Down:
				dry, json = input.Dry, input.JSON
			case *Status:
				json = input.JSON
			case *Transcript:
				json = input.JSON
			case *Refresh:
				dry, json = input.Dry, input.JSON
			case *Reprompt:
				dry, json = input.Dry, input.JSON
			case *Apply:
				dry, json = input.Dry, input.JSON
			case *Nudge:
				dry = input.Dry
			case *Stop:
				dry = input.Dry
			case *Tell:
				dry = input.Dry
			case *Hire:
				dry, json = input.Dry, input.JSON
			case *Install:
				dry = input.Dry
			case *Migrate:
				dry = input.Dry
			case *Cheat:
				ai = input.AI
			case *Serve:
				noOpen = input.NoOpen
			}
			if dry != tt.dry {
				t.Fatalf("Parse(%v).Dry = %v, want %v", tt.argv, dry, tt.dry)
			}
			if json != tt.json {
				t.Fatalf("Parse(%v).JSON = %v, want %v", tt.argv, json, tt.json)
			}
			if ai != tt.ai {
				t.Fatalf("Parse(%v).AI = %v, want %v", tt.argv, ai, tt.ai)
			}
			if noOpen != tt.noOpen {
				t.Fatalf("Parse(%v).NoOpen = %v, want %v", tt.argv, noOpen, tt.noOpen)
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

// TestKindsCoversEveryCommand: Kinds is what the cheatsheet tests walk, so a
// command in the parser table, or Version, that is missing from it would leave
// that command unchecked.
func TestKindsCoversEveryCommand(t *testing.T) {
	inKinds := map[Kind]bool{}
	for _, kind := range Kinds {
		inKinds[kind] = true
	}
	for kind := range allowed {
		if !inKinds[kind] {
			t.Errorf("Kinds misses the command %q from the allowed table", commandName(kind))
		}
	}
	if !inKinds[KindVersion] {
		t.Errorf("Kinds misses the command %q", commandName(KindVersion))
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
	if command, err := Parse([]string{"up", "demo", "--timeout", "1", "--help"}); err != nil || command.kind() != KindHelp {
		t.Errorf("--help did not precede timeout range validation: %v, %v", command, err)
	}
}

func commandName(kind Kind) string {
	if s := specOf(kind); s != nil {
		return s.Name
	}
	return "help"
}

// Parse reads argv without choosing a language.
func Parse(argv []string) (Command, error) { return Read(argv).Command() }
