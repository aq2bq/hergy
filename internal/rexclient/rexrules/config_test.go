package rexrules

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEffectiveResumeRuleFormsFromRex(t *testing.T) {
	raw, err := os.ReadFile("testdata/rex-config-resume-rules.json")
	if err != nil {
		t.Fatal(err)
	}
	config, err := ReadConfig(raw)
	if err != nil {
		t.Fatalf("could not read Rex's reported rules: %v", err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	rules := config.EffectiveRules()
	record := []string{"claude", "--resume", "01234567-89ab-cdef-0123-456789abcdef",
		"--add-dir", "one path", "another path", "--allowedTools", "a", "b",
		"--debug", "--settings", "one value"}
	for _, cwd := range []string{filepath.Join(home, "sample", "work"), "/private/tmp/sample/work"} {
		if got := CheckAny(rules, record, cwd); !got.Fits() {
			t.Fatalf("built-in Claude rule did not match: %+v", got)
		}
	}
	if got := CheckAny(rules, record, home); got.Reason != WrongDir {
		t.Fatalf("a directory outside both listed directories matched: %+v", got)
	}
	watch := []string{"/opt/hergy/bin/hergy", "--zero", "turns", "ses_123", "--single", "one value", "sample", "file"}
	if got := CheckWatcher(rules, watch, filepath.Join(home, "sample")); !got.Fits() {
		t.Fatalf("detected watcher did not match: %+v", got)
	}
}

func TestUnknownRuleSyntaxDefersOnlyTheMatchingProgram(t *testing.T) {
	for _, rule := range []string{
		`{"command":["hergy","turns",{"match":"future"}],"detect":true}`,
		`{"command":["hergy","turns",{"match":"name"}],"detect":true,"flags":{"--probe":{"1":"keep","values":"future"}}}`,
		`{"command":["hergy","turns",{"match":"name"}],"detect":true,"future":true}`,
	} {
		config, err := ReadConfig([]byte(`{"resume_rules":[{"name":"watch","rule":` + rule + `}]}`))
		if err != nil {
			t.Fatalf("the rest of the configuration became unreadable: %v", err)
		}
		rules := config.EffectiveRules()
		if got := CheckWatcher(rules, []string{"/opt/bin/hergy", "turns", "sample", "--probe"}, ""); !got.Uncertain || got.Reason != "" {
			t.Fatalf("expected Rex to make the decision: %+v", got)
		}
		if got := CheckAny(rules, []string{"codex", "resume", "unknown"}, ""); got.Reason != NoRule {
			t.Fatalf("an unrelated rule masked a missing rule: %+v", got)
		}
	}
}

func TestReportedAndDetectedExecutableNamesAreDifferent(t *testing.T) {
	names := []Rule{{Name: "watch", Detect: true, Command: []Word{Literal("hergy"), Literal("turns"), Name()}}}
	if got := CheckWatcher(names, []string{"/opt/bin/hergy", "turns", "sample"}, ""); !got.Fits() {
		t.Fatalf("a detected path should match its basename: %+v", got)
	}
	reported := []Rule{{Name: "opencode", Detect: true, Command: []Word{Literal("hergy"), Literal("__rex-opencode"), Name()}}}
	if got := CheckAny(reported, []string{"/opt/bin/hergy", "__rex-opencode", "sample"}, ""); got.Reason != NoRule {
		t.Fatalf("the reported launcher requires its path: %+v", got)
	}
}

func TestUnrestrictedDirectoryAndNoValueForms(t *testing.T) {
	for _, dir := range []string{`false`, `"/tmp/sample"`} {
		raw := []byte(`{"resume_rules":[{"name":"tool","rule":{"command":["tool"],"detect":true,"dir":` + dir +
			`,"flags":{"--quiet":{"action":"keep","values":"none"}}}}]}`)
		config, err := ReadConfig(raw)
		if err != nil {
			t.Fatal(err)
		}
		rules := config.EffectiveRules()
		if got := CheckWatcher(rules, []string{"tool", "--quiet"}, "/tmp/sample"); !got.Fits() {
			t.Fatalf("the rule with dir form %s did not match: %+v", dir, got)
		}
		if got := CheckWatcher(rules, []string{"tool", "--quiet=private"}, "/tmp/sample"); got.Reason != FlagValue {
			t.Fatalf("a valueless flag accepted a value: %+v", got)
		}
	}
}

func TestDetectMatchesLiteralFlagsInTheCommandBeforeLookingUpExtraFlags(t *testing.T) {
	raw, err := os.ReadFile("testdata/rex-config-resume-rules.json")
	if err != nil {
		t.Fatal(err)
	}
	config, err := ReadConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	var watcher []Rule
	for _, rule := range config.EffectiveRules() {
		if rule.Name == "hergy-turns" {
			watcher = append(watcher, rule)
		}
	}
	command := []string{"/opt/bin/hergy", "turns", "sample", "-C", "/project", "--lang", "ja"}
	if got := CheckWatcher(watcher, command, "/project"); !got.Fits() {
		t.Fatalf("the hand-written watcher rule did not match: %+v", got)
	}
	command[len(command)-1] = "en"
	if got := CheckWatcher(watcher, command, "/project"); got.Reason != NoRule {
		t.Fatalf("an unmatched command word should not be reported as an unlisted flag: %+v", got)
	}
}
