package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/options"
)

func TestHireDryWorkerPromptAddsNoTeammates(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "dev")
	writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "dev", "team.yaml"),
		"version: 1\ndescription: a description for the test\nmembers:\n"+
			"  - name: lead\n    role: lead\n    profile: dev\n"+
			"workers:\n  - from: lead\n    purpose: research\n    profile: dev\n"+
			"turns:\n  - human -> lead\n  - lead -> human\n")
	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"),
		"version: 1\nprofiles:\n  dev:\n    kind: claude\n")

	got := mustRun(t, "hire", "researcher", "--purpose", "research",
		"--task", "read the docs", "--team", "dev", "--dry")
	if !strings.Contains(got, "A worker adds no teammates") {
		t.Fatalf("the worker's prompt does not say it adds no teammates:\n%s", got)
	}
	if strings.Contains(got, "hergy hire") {
		t.Fatalf("the worker's prompt tells it to hire:\n%s", got)
	}
}

func TestHireNamesTheWorkerAfterTheTeam(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "dev")
	writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "dev", "team.yaml"),
		"version: 1\ndescription: a description for the test\nmembers:\n"+
			"  - name: lead\n    role: lead\n    profile: dev\n"+
			"workers:\n  - from: lead\n    purpose: research\n    profile: dev\n"+
			"turns:\n  - human -> lead\n  - lead -> human\n")
	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"),
		"version: 1\nprofiles:\n  dev:\n    kind: claude\n")

	got := mustRun(t, "hire", "researcher", "--purpose", "research",
		"--task", "read the docs", "--team", "dev", "--dry")
	for _, line := range []string{
		"mode: spawn",
		"member: dev-researcher",
		"    You are dev-researcher on team instance dev, a research worker hired by dev-lead.",
	} {
		if !strings.Contains(got, line+"\n") {
			t.Fatalf("hire --dry is missing %q:\n%s", line, got)
		}
	}
	if !strings.Contains(got, "hergy tell dev-lead") {
		t.Fatalf("the worker's prompt does not say its pane is handed to the member that hired it:\n%s", got)
	}
}

func TestHirePurposeOutsideWorkers(t *testing.T) {
	t.Run("a purpose no member hires for", func(t *testing.T) {
		workersFixture(t)
		_, stderr, code := run("hire", "w", "--purpose", "未知", "--task", "t", "--team", "dev", "--dry")
		if code == 0 {
			t.Fatal("hire with a purpose outside workers: succeeded")
		}
		for _, want := range []string{"error:", "未知", "調査", "実装"} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("the error does not name %q:\n%s", want, stderr)
			}
		}
		if strings.Contains(stderr, "[[") {
			t.Fatalf("the error prints an untranslated key:\n%s", stderr)
		}
	})

	t.Run("a purpose another member hires for", func(t *testing.T) {
		f := newFixture(t)
		mustRun(t, "new", "dev")
		writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "dev", "team.yaml"),
			"version: 1\ndescription: a description for the test\nmembers:\n"+
				"  - name: lead\n    role: lead\n    profile: seeker\n"+
				"  - name: spec\n    role: spec\n    profile: seeker\n"+
				"workers:\n"+
				"  - from: lead\n    purpose: 実装\n    profile: developer\n"+
				"  - from: spec\n    purpose: 調査\n    profile: seeker\n"+
				"turns:\n  - human -> lead\n  - lead -> human\n  - lead -> spec\n  - spec -> lead\n")
		writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"),
			"version: 1\nprofiles:\n  seeker:\n    kind: claude\n  developer:\n    kind: codex\n")

		writeFile(t, filepath.Join(f.proj, ".hergy", "roles", "spec.md"),
			"- hand the turn to lead\n")

		_, stderr, code := run("hire", "w", "--from", "lead", "--purpose", "調査", "--task", "t", "--team", "dev", "--dry")
		if code == 0 {
			t.Fatal("hire for another member's purpose succeeded")
		}
		for _, want := range []string{"lead", "調査", "実装"} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("the error does not name %q:\n%s", want, stderr)
			}
		}
	})

	t.Run("--profile is gone", func(t *testing.T) {
		workersFixture(t)
		_, stderr, code := run("hire", "w", "--profile", "seeker", "--purpose", "調査", "--task", "t", "--team", "dev", "--dry")
		if code == 0 {
			t.Fatal("hire --profile succeeded")
		}
		for _, want := range []string{"--profile", "workers:"} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("the error does not name %q:\n%s", want, stderr)
			}
		}
		if strings.Contains(stderr, "unknown option") {
			t.Fatalf("--profile is refused as an unknown option, not as a flag that is gone:\n%s", stderr)
		}
	})

	t.Run("a purpose the entry names hires", func(t *testing.T) {
		workersFixture(t)
		stdout, stderr, code := run("hire", "w", "--purpose", "実装", "--task", "t", "--team", "dev", "--dry")
		if code != 0 {
			t.Fatalf("hire for a purpose workers: names: exit %d\nstderr:\n%s", code, stderr)
		}
		if !strings.Contains(stdout, "mode: spawn") || !strings.Contains(stdout, "profile: developer") {
			t.Fatalf("hire did not plan the worker with the paired profile:\n%s", stdout)
		}
		if stderr != "" {
			t.Fatalf("hire for a purpose workers: names noted something:\n%s", stderr)
		}
	})
}

func TestHirePurposeNobodyHiresFor(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "dev")
	writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "dev", "team.yaml"),
		"version: 1\ndescription: a description for the test\nmembers:\n"+
			"  - name: lead\n    role: lead\n    profile: seeker\n"+
			"  - name: spec\n    role: spec\n    profile: seeker\n"+
			"workers:\n"+
			"  - from: lead\n    purpose: 実装\n    profile: developer\n"+
			"  - from: spec\n    purpose: 調査\n    profile: seeker\n"+
			"turns:\n  - human -> lead\n  - lead -> human\n  - lead -> spec\n  - spec -> lead\n")
	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"),
		"version: 1\nprofiles:\n  seeker:\n    kind: claude\n  developer:\n    kind: codex\n")
	writeFile(t, filepath.Join(f.proj, ".hergy", "roles", "spec.md"),
		"- hand the turn to lead\n")

	_, stderr, code := run("hire", "w", "--purpose", "デザイン", "--task", "t", "--team", "dev", "--dry")
	if code == 0 {
		t.Fatal("hire for a purpose nobody hires for succeeded")
	}
	for _, want := range []string{"デザイン", "--from", "lead: 実装 / spec: 調査"} {
		if want == "--from" {

			if strings.Contains(stderr, want) {
				t.Fatalf("the refusal asks for --from, which would not help:\n%s", stderr)
			}
			continue
		}
		if !strings.Contains(stderr, want) {
			t.Fatalf("the error does not name %q:\n%s", want, stderr)
		}
	}

	_, stderr, code = run("hire", "w", "--purpose", "デザイン", "--task", "t", "--team", "dev", "--dry", "--lang", "ja")
	if code == 0 {
		t.Fatal("hire for a purpose nobody hires for succeeded (ja)")
	}
	if !strings.Contains(stderr, "lead: 実装 / spec: 調査") {
		t.Fatalf("the English refusal does not list who may hire for what:\n%s", stderr)
	}
}

func TestHireFromIsOptionalWithOneCandidate(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "dev")
	writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "dev", "team.yaml"),
		"version: 1\ndescription: a description for the test\nmembers:\n"+
			"  - name: lead\n    role: lead\n    profile: seeker\n"+
			"  - name: other\n    role: lead\n    profile: seeker\n"+
			"workers:\n"+
			"  - from: lead\n    purpose: 調査\n    profile: seeker\n"+
			"turns:\n  - human -> lead\n  - lead -> other\n  - other -> human\n")
	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"),
		"version: 1\nprofiles:\n  seeker:\n    kind: claude\n")

	got := mustRun(t, "hire", "researcher", "--purpose", "調査", "--task", "read", "--team", "dev", "--dry")
	if !strings.Contains(got, "member: dev-researcher") {
		t.Fatalf("hire without --from did not pick the one member hiring for 調査:\n%s", got)
	}

	writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "dev", "team.yaml"),
		"version: 1\ndescription: a description for the test\nmembers:\n"+
			"  - name: lead\n    role: lead\n    profile: seeker\n"+
			"  - name: other\n    role: lead\n    profile: seeker\n"+
			"workers:\n"+
			"  - from: lead\n    purpose: 調査\n    profile: seeker\n"+
			"  - from: other\n    purpose: 調査\n    profile: seeker\n"+
			"turns:\n  - human -> lead\n  - lead -> other\n  - other -> human\n")
	_, stderr, code := run("hire", "researcher", "--purpose", "調査", "--task", "read", "--team", "dev", "--dry")
	if code == 0 {
		t.Fatal("hire without --from succeeded with two members hiring for the purpose")
	}
	for _, want := range []string{"--from", "lead, other"} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("the error does not name %q:\n%s", want, stderr)
		}
	}

	if strings.Contains(stderr, "dev-lead") || strings.Contains(stderr, "dev-other") {
		t.Fatalf("the error names the full agent names, not the short ones:\n%s", stderr)
	}
}

func TestCheatPeopleLeadsWithTheFirstSteps(t *testing.T) {
	newFixture(t)
	tests := []struct {
		lang  string
		steps []string
	}{
		{"en", []string{"hergy new myteam", "edit team.yaml", "hergy up myteam"}},
		{"ja", []string{"hergy new myteam", "edit team.yaml", "hergy up myteam"}},
	}
	for _, tt := range tests {
		t.Run(tt.lang, func(t *testing.T) {
			got := mustRun(t, "cheat", "--lang", tt.lang)
			at := -1
			for _, step := range tt.steps {
				next := strings.Index(got, step)
				if next < 0 {
					t.Fatalf("cheat (%s) does not hold the step %q:\n%s", tt.lang, step, got)
				}
				if next < at {
					t.Fatalf("cheat (%s) has the steps out of order at %q:\n%s", tt.lang, step, got)
				}
				at = next
			}
			for _, command := range options.Commands() {
				if !strings.Contains(got, "hergy "+command) {
					t.Errorf("cheat (%s) does not name the command %q", tt.lang, command)
				}
			}
		})
	}
}

func TestCheatNeedsNoSettingsOrRex(t *testing.T) {
	f := newFixture(t)
	t.Setenv("REX_BIN_DIR", filepath.Join(f.cfg, "no-such-rex"))
	configPath := filepath.Join(f.cfg, "hergy", "config.yaml")
	if _, err := os.Stat(configPath); err == nil {
		t.Fatal("the fixture unexpectedly already has a config.yaml")
	}
	for _, argv := range [][]string{{"cheat"}, {"cheat", "--ai"}} {
		stdout, stderr, code := run(argv...)
		if code != 0 {
			t.Fatalf("%v: exit %d\nstderr:\n%s", argv, code, stderr)
		}
		if strings.TrimSpace(stdout) == "" {
			t.Fatalf("%v printed nothing", argv)
		}
	}

	writeFile(t, configPath, "version: 2\n")
	for _, argv := range [][]string{{"cheat"}, {"cheat", "--ai"}} {
		if _, stderr, code := run(argv...); code != 0 {
			t.Fatalf("%v with a broken config.yaml: exit %d\nstderr:\n%s", argv, code, stderr)
		}
	}
}

func TestTeamCommandWithoutArgumentStopsWhenNone(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "qw")

	_, stderr, code := run("reprompt", "lead", "--dry")
	if code == 0 {
		t.Fatal("reprompt --dry with no team and no registration succeeded")
	}
	for _, want := range []string{"--dry does not read Rex", "--team"} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("reprompt --dry with no team does not say %q:\n%s", want, stderr)
		}
	}
}

func TestUpStopsOnAGraphTheDefinitionCannotHold(t *testing.T) {
	f := newFixture(t)
	seedRunningTeam(t, f.proj, "demo", "demo")

	writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml"),
		"version: 1\ndescription: a description for the test\nmembers:\n"+
			"  - name: lead\n    role: lead\n    profile: dev\n"+
			"  - name: builder\n    role: builder\n    profile: dev\n")
	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"),
		"version: 1\nprofiles:\n  dev:\n    kind: claude\n")

	want := []string{
		"the human hands the turn to nobody",
		"lead hands the turn to nobody",
		"builder hands the turn to nobody",
		"no turn reaches the human",
	}
	stdout, stderr, code := run("up", "demo", "--dry")
	if code == 0 {
		t.Fatal("up --dry succeeded with a graph the definition cannot hold")
	}
	if stdout != "" {
		t.Errorf("up --dry wrote to stdout:\n%s", stdout)
	}
	for _, sentence := range want {
		if !strings.Contains(stderr, sentence) {
			t.Errorf("up --dry does not say %q:\n%s", sentence, stderr)
		}
	}

	teamYAML := filepath.Join(".hergy", "teams", "demo", "team.yaml")
	if got := strings.Count(stderr, teamYAML); got != 1 {
		t.Errorf("up --dry names %s %d times, want it once at the front:\n%s", teamYAML, got, stderr)
	}

	out, _, code := run("validate")
	if code == 0 {
		t.Fatal("validate found no problem in a graph the definition cannot hold")
	}
	for _, sentence := range want {
		if !strings.Contains(out, sentence) {
			t.Errorf("validate does not say %q:\n%s", sentence, out)
		}
	}
	for line := range strings.SplitSeq(out, "\n") {
		if strings.Contains(line, want[0]) && strings.Count(line, teamYAML) != 1 {
			t.Errorf("validate's detail line names %s %d times, want once:\n%s", teamYAML, strings.Count(line, teamYAML), line)
		}
	}

}

func TestValidateSaysTheLedgerWasNotRead(t *testing.T) {
	ledgerFixture(t)
	stdout, _, code := run("validate")
	if code != 0 {
		t.Fatalf("validate stopped when the ledger could not be read:\n%s", stdout)
	}
	want := "  " + i18n.T("label.ledger") + ": " + i18n.T("validate.ledger_unreadable") + "\n"
	if !strings.Contains(stdout, want) {
		t.Errorf("validate does not say the ledger was not read:\nwant %q\ngot:\n%s", want, stdout)
	}
	if strings.Contains(stdout, i18n.T("label.warning")+":") {
		t.Errorf("an unread ledger is printed as a warning:\n%s", stdout)
	}
}

func TestShowPrintsTheLedger(t *testing.T) {
	ledgerFixture(t)
	got := mustRun(t, "show", "demo")
	want := i18n.T("label.ledger") + ": req approve by lead" + i18n.T("list.separator") + "question to human by lead\n"
	if !strings.Contains(got, want) {
		t.Errorf("show does not print the ledger:\nwant %q\ngot:\n%s", want, got)
	}
}

func ledgerFixture(t *testing.T) {
	t.Helper()
	f := newFixture(t)
	writeFile(t, filepath.Join(f.proj, "gy.toml"), "[scopes.common]\n")
	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"),
		"version: 1\nprofiles:\n  claude-default:\n    kind: claude\n")
	for _, role := range []string{"lead", "designer"} {
		writeFile(t, filepath.Join(f.proj, ".hergy", "roles", role+".md"),
			"- one\n")
	}
	writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml"),
		"version: 1\ndescription: a description for the test\nmembers:\n"+
			"  - name: lead\n    role: lead\n    profile: claude-default\n"+
			"  - name: designer\n    role: designer\n    profile: claude-default\n"+
			"turns:\n  - human -> lead\n  - lead -> designer\n  - designer -> lead\n  - lead -> human\n"+
			"ledger:\n  - req approve by lead\n  - question to human by lead\n")
}

func TestDryTeamSelectionUsesTheCurrentRegistrations(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	seedRunningTeam(t, f.proj, "first", "demo")
	hasFirst := mustRun(t, "reprompt", "lead", "--dry")
	if !strings.Contains(hasFirst, "first-lead") || !strings.HasSuffix(hasFirst, "next: reprompt lead --team first\n") {
		t.Fatalf("implicit alias plan = %s", hasFirst)
	}
	seedRunningTeam(t, f.proj, "second", "demo")
	if _, stderr, code := run("reprompt", "lead", "--dry"); code == 0 ||
		!strings.Contains(stderr, "first") || !strings.Contains(stderr, "second") {
		t.Fatalf("ambiguous result = %d, %s", code, stderr)
	}
	got := mustRun(t, "reprompt", "lead", "--team", "second", "--dry")
	if !strings.Contains(got, "second-lead") || strings.Contains(got, "first-lead") ||
		!strings.HasSuffix(got, "next: reprompt lead --team second\n") {
		t.Fatalf("explicit alias plan = %s", got)
	}
}

func TestFocusRejectsDry(t *testing.T) {
	newFixture(t)
	_, stderr, code := run("focus", "lead", "--team", "demo", "--dry")
	if code == 0 || !strings.Contains(stderr, "--dry") {
		t.Fatalf("focus dry result = %d %s", code, stderr)
	}
}

func TestDryPrintsWhatWouldBeSentAndSendsNothing(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	trace := filepath.Join(root, "calls")

	for _, c := range []struct {
		argv []string
		want string
	}{
		{[]string{"nudge", "lead", "--team", "demo", "--dry"}, "would send to demo-lead: From the human: Please carry on."},
		{[]string{"tell", "lead", "hello", "--from", "builder", "--team", "demo", "--dry"}, "would send to demo-lead: From demo-builder: hello"},
		{[]string{"stop", "builder", "--team", "demo", "--dry"}, "would stop demo-builder"},
	} {
		if got := mustRun(t, c.argv...); !strings.Contains(got, c.want) {
			t.Errorf("%v = %q, want %q", c.argv, got, c.want)
		}
	}
	if _, err := os.Stat(trace); !os.IsNotExist(err) {
		t.Fatalf("dry sent a command to Rex: %v", err)
	}
}
