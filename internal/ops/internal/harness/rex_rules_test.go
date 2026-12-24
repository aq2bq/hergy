package harness

import (
	"path/filepath"
	"testing"

	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/ops/internal/rexrules"
)

func TestRexResumeRulesCoverEveryDriverPlan(t *testing.T) {
	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)
	t.Setenv("CODEX_HOME", t.TempDir())
	here := Here{Bin: launcherExecutable(), StateDir: filepath.Join(stateHome, "hergy")}
	for kind := range drivers {
		t.Run(kind, func(t *testing.T) {
			driver := Lookup(kind)
			rule, ok := driver.RexResumeRule(here)
			if !ok {
				t.Fatal("driver has no Rex resume rule")
			}
			if kind == "claude" {
				if !rule.BuiltIn || rule.Extend {
					t.Fatal("Claude must use Rex's own rule")
				}
				// Rex 1.0.1 keeps these flags in its built-in Claude rule.
				rule.Flags = rexrules.Keep("--settings --model", "")
			}
			member := &definition.Start{Kind: kind, Short: fixtureShortName("lead"), Cwd: t.TempDir(),
				Args: []string{"--model", "fixture"}}
			if kind == "opencode" {
				member.Args = []string{"--standalone"}
			}
			Wire(member, "demo", here)
			program, err := driver.Plan(Invocation{
				Member: member, Team: "demo", Generation: "generation", Attempt: "ATTEMPT", Env: map[string]string{},
			})
			if err != nil {
				t.Fatal(err)
			}
			if problem := driver.CheckRexResume([]rexrules.Rule{rule}, program.Command, member.Cwd, ""); problem.Reason != "" {
				t.Fatalf("planned command does not match its rule: %+v", problem)
			}
		})
	}
}
