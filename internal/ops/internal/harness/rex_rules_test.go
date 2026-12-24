package harness

import (
	"path/filepath"
	"testing"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/ops/internal/rexrules"
)

func checkRexResumePlan(t *testing.T, kind agentkind.Kind, args []string, adjustRule func(rexrules.Rule) rexrules.Rule) {
	t.Helper()
	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)
	t.Setenv("CODEX_HOME", t.TempDir())
	here := Here{Bin: launcherExecutable(), StateDir: filepath.Join(stateHome, "hergy")}
	driver := Lookup(kind)
	resume, ok := driver.RexResume()
	if !ok {
		t.Fatal("driver has no Rex resume rule")
	}
	rule := resume.Rule(here)
	if adjustRule != nil {
		rule = adjustRule(rule)
	}
	member := &staffing.MemberStart{Kind: kind, Short: fixtureShortName("lead"), Cwd: t.TempDir(), Args: args}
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
}
