package rexrules

import (
	"slices"
	"strings"
	"testing"
)

func TestResumeFlagsMirrorRexWithoutReturningValues(t *testing.T) {
	rule := Rule{Command: []Word{Literal("codex"), Literal("resume"), UUID()}, Flags: Keep("-m --model", "")}
	prefix := []string{"codex", "resume", "01234567-89ab-cdef-0123-456789abcdef"}
	for _, args := range [][]string{{"--model", "secret"}, {"--model=secret"}, {"-m", "secret"}} {
		if got := rule.Check(slices.Concat(prefix, args), ""); got.Reason != "" {
			t.Fatalf("wanted no mismatch, got %+v", got)
		}
	}
	for _, tc := range []struct {
		args []string
		flag string
	}{
		{[]string{"-msecret"}, "-m"},
		{[]string{"--unlisted=secret"}, "--unlisted"},
		{[]string{"--unlisted", "secret"}, "--unlisted"},
	} {
		got := rule.Check(slices.Concat(prefix, tc.args), "")
		if got.Reason != FlagNotListed || !slices.Equal(got.Flags, []string{tc.flag}) {
			t.Fatalf("wanted only flag name %q, got %+v", tc.flag, got)
		}
	}
}

func TestLuaExtendsCodexWithoutReplacingBuiltIns(t *testing.T) {
	got := string(Lua([]Rule{
		{Name: "claude", BuiltIn: true},
		{Name: "codex", BuiltIn: true, Extend: true, Detect: true, Flags: Keep("-m", "--no-daemon")},
		{Name: "hergy-opencode", Command: []Word{Literal(`/bin/hergy`), Literal("__rex-opencode"), Literal(`/state/"lab"`), Name(), Name()}, Detect: true},
	}))
	for _, line := range []string{
		OwnershipMark,
		`rex.set("resume.trust.codex.detect", true)`,
		`rex.set("resume.trust.codex.flags.-m", { "keep", values = 1 })`,
		`rex.set("resume.trust.codex.flags.--no-daemon", "keep")`,
		`command = { "/bin/hergy", "__rex-opencode", "/state/\"lab\"", rex.match.name, rex.match.name }`,
	} {
		if !strings.Contains(got, line) {
			t.Fatalf("missing %s from %s", line, got)
		}
	}
	if strings.Contains(got, "resume.trust.claude") || strings.Contains(got, `"resume.trust.codex",`) {
		t.Fatalf("replaced a built-in rule: %s", got)
	}
}
