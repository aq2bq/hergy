package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// The -h text is written from the same table the run uses, so it cannot
// fall behind: every gate, its rule and every pinned tool are in it.
func TestUsageIsWrittenFromTheTable(t *testing.T) {
	text := usage()
	for _, g := range gates {
		line := "  " + g.name + " "
		if !strings.Contains(text, line) {
			t.Errorf("usage lacks the gate %q", g.name)
		}
		if !strings.Contains(text, string(g.rule)) {
			t.Errorf("usage lacks the rule %q of %s", g.rule, g.name)
		}
	}
	for _, tool := range tools {
		if !strings.Contains(text, tool.pkg+"@"+tool.version) {
			t.Errorf("usage lacks the tool %s@%s", tool.pkg, tool.version)
		}
	}
}

func TestEveryGateHasARuleAndAnAbout(t *testing.T) {
	seen := map[string]bool{}
	for _, g := range gates {
		if g.rule != Hard && g.rule != Ratchet {
			t.Errorf("gate %s: rule %q is neither Hard nor Ratchet", g.name, g.rule)
		}
		if g.about == "" || g.run == nil {
			t.Errorf("gate %s: lacks an about or a run", g.name)
		}
		if seen[g.name] {
			t.Errorf("gate %s is listed twice", g.name)
		}
		seen[g.name] = true
	}
}

func TestSelectGatesRefusesAnUnknownName(t *testing.T) {
	if _, err := selectGates([]string{"lint", "nope"}); err == nil || !strings.Contains(err.Error(), `"nope"`) {
		t.Fatalf("selectGates(lint nope) = %v, want an error naming nope", err)
	}
	rest, err := selectGates([]string{"-e2e", "-reading"})
	if err != nil || len(rest) != len(gates)-2 {
		t.Fatalf("selectGates(-e2e -reading) = %d gates, %v, want every gate but two", len(rest), err)
	}
	for _, g := range rest {
		if g.name == "e2e" || g.name == "reading" {
			t.Fatalf("selectGates(-e2e -reading) kept %s", g.name)
		}
	}
	if _, err := selectGates([]string{"-e2e", "fmt"}); err == nil {
		t.Fatal("selectGates(-e2e fmt) mixed the two forms and passed")
	}
	if _, err := selectGates([]string{"-nope"}); err == nil || !strings.Contains(err.Error(), `"-nope"`) {
		t.Fatalf("selectGates(-nope) = %v, want an error naming -nope", err)
	}
	got, err := selectGates([]string{"vuln", "fmt"})
	if err != nil || len(got) != 2 || got[0].name != "vuln" || got[1].name != "fmt" {
		t.Fatalf("selectGates(vuln fmt) = %v, %v", got, err)
	}
}

func TestLintGateAllowsParallelRunners(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake lint executable uses a shell script")
	}
	dir := t.TempDir()
	lint := filepath.Join(dir, "golangci-lint")
	if err := os.WriteFile(lint, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	stamp := tools["golangci-lint"].version + " " + runtime.Version() + "\n"
	if err := os.WriteFile(lint+".version", []byte(stamp), 0o600); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	r := runner{root: dir, bin: dir, stdout: &out}
	if err := r.lintGate(); err != nil {
		t.Fatalf("lint gate: %v\n%s", err, out.String())
	}
	_, args, _ := strings.Cut(out.String(), "\n")
	if want := "run\n--allow-parallel-runners\n./...\n"; args != want {
		t.Fatalf("lint arguments = %q, want %q", args, want)
	}
}

func TestCIGatesIncludePythonTools(t *testing.T) {
	selected, err := selectGates([]string{"-e2e"})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"release", "rexlab"} {
		if !slices.ContainsFunc(selected, func(g gate) bool {
			return g.name == name && g.rule == Hard
		}) {
			t.Errorf("selectGates(-e2e) must include %s as a hard gate", name)
		}
	}
}

func TestGatesForPicksWhatAChangeCanFail(t *testing.T) {
	names := func(paths ...string) string {
		var out []string
		for _, g := range gatesFor(paths) {
			out = append(out, g.name)
		}
		return strings.Join(out, " ")
	}
	cases := []struct {
		paths []string
		want  string
	}{
		{nil, ""},
		{[]string{"README.md"}, "words test"},
		{[]string{specificationPath}, "words test"},
		{[]string{"docs/other.md"}, "test"},
		{[]string{"internal/archspec/layers.go"}, "words fmt tidy fix lint arch test coverage deadcode"},
		{[]string{"internal/agentcli/agy_profile.go"}, "words fmt tidy fix lint arch test e2e coverage deadcode"},
		{[]string{"internal/staffing/plan.go"}, "words fmt tidy fix lint arch test e2e coverage deadcode"},
		{[]string{"internal/recovery/phase.go"}, "words fmt tidy fix lint arch rexlab test e2e coverage deadcode"},
		{[]string{"internal/cli/serve.go"}, "fmt tidy fix lint arch test e2e coverage deadcode"},
		{[]string{"internal/cli/serve_test.go"}, "fmt fix lint arch test coverage deadcode"},
		{[]string{"tools/check/diff.go"}, "words fmt fix lint arch test coverage deadcode"},
		{[]string{"tools/release/test_switch_teams.py"}, "release test"},
		{[]string{"tools/rexlab/test_recovery_source.py"}, "rexlab test"},
		{[]string{"internal/recovery/statefile/store.go"}, "fmt tidy fix lint arch rexlab test e2e coverage deadcode"},
		{[]string{"internal/app/internal/recovery/step.go"}, "words fmt tidy fix lint arch rexlab test e2e coverage deadcode"},
		{[]string{"internal/app/turn_recovery.go"}, "words fmt tidy fix lint arch rexlab test e2e coverage deadcode"},
		{[]string{"internal/app/turns_rex.go"}, "words fmt tidy fix lint arch rexlab test e2e coverage deadcode"},
		{[]string{"internal/app/install.go"}, "words fmt tidy fix lint arch test e2e coverage deadcode"},
		{[]string{"internal/web/src/roles/main.tsx"}, "words webbuild types unit arch test e2e"},
		{[]string{"internal/web/static/app.js"}, "webbuild test e2e"},
		{[]string{"internal/web/static/app.css"}, "test e2e"},
		{[]string{"internal/web/templates/roles_v2.html"}, "webbuild test e2e"},
		{[]string{"internal/web/tsconfig.json"}, "webbuild types unit test e2e"},
		{[]string{"internal/cheat/cheat.go"}, "words fmt tidy fix lint arch test coverage deadcode"},
		{[]string{"internal/options/help.go"}, "words fmt tidy fix lint arch test coverage deadcode"},
		{[]string{"internal/cli/apply_cli.go"}, "fmt tidy fix lint arch test coverage deadcode"},
		{[]string{"internal/cli/apply.go"}, "fmt tidy fix lint arch test e2e coverage deadcode"},
		{[]string{"tools/webvendor/build-site.js"}, "webbuild test deadcode"},
		{[]string{"tools/webtools/eslint.config.js"}, "names apitypes types unit test"},
		{[]string{"internal/apicontract/openapi.yaml"}, "apitypes test e2e"},
		{[]string{"internal/apicontract/openapi.yaml", "internal/web/src/lib/api.ts"}, "words webbuild apitypes types unit arch test e2e"},
		{[]string{"internal/web/jstest/resource.test.js"}, "names unit test"},
		{[]string{"e2e/tests/home.spec.ts"}, "test reading e2e"},
		{[]string{"go.sum"}, "tidy lint test e2e deadcode vuln"},
		{[]string{".testcoverage.yml", "skills/hergy/SKILL.md"}, "words test coverage"},
	}
	for _, c := range cases {
		if got := names(c.paths...); got != c.want {
			t.Errorf("gatesFor(%v) = %q, want %q", c.paths, got, c.want)
		}
	}
}

func TestSplitSpecsTakesTheWalksOutOfTheGateNames(t *testing.T) {
	args, specs := splitSpecs([]string{"e2e", "tests/profiles.spec.ts", "tests/nav.spec.ts"})
	if len(args) != 1 || args[0] != "e2e" || len(specs) != 2 || specs[1] != "tests/nav.spec.ts" {
		t.Fatalf("splitSpecs = %v, %v", args, specs)
	}
	if _, specs := splitSpecs([]string{"lint", "test"}); specs != nil {
		t.Fatalf("no spec named must keep every walk (nil), got %v", specs)
	}
	if err := run([]string{"lint", "tests/nav.spec.ts"}); err == nil {
		t.Fatal("a spec with a gate other than e2e must be refused")
	}
}
