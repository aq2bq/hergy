package agentcli

import (
	"maps"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
)

func checkRexResumePlan(t *testing.T, kind agentkind.Kind, args []string, wantRule func(Here) rexrules.Rule, builtInFlags rexrules.Flags) {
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
	want := wantRule(here)
	// The launch check below exercises the rule's flags with real argv.
	got := rule
	got.Flags = nil
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("driver's Rex rule = %+v, want %+v", got, want)
	}
	if builtInFlags != nil {
		combined := maps.Clone(builtInFlags)
		maps.Copy(combined, rule.Flags)
		rule.Flags = combined
	}
	member := LaunchInput{Kind: kind, Short: "lead", Cwd: t.TempDir(), Args: args}
	member.Signal = Wire(member, "demo", here)
	program, err := driver.Plan(Invocation{
		Member: member, Instance: "demo", Generation: "generation", Attempt: "ATTEMPT", Env: map[string]string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if problem := driver.CheckRexResume([]rexrules.Rule{rule}, program.Command, member.Cwd, ""); problem.Reason != "" {
		t.Fatalf("planned command does not match its rule: %+v", problem)
	}
}
