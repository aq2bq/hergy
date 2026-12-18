package host

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/ops/internal/harness"
	"github.com/aq2bq/hergy/internal/ops/internal/herdr"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
)

func TestRexOpenCodeStartsTheLauncher(t *testing.T) {
	for _, replace := range []bool{false, true} {
		method := "startRex"
		if replace {
			method = "ReplaceBlock"
		}
		t.Run(method, func(t *testing.T) {
			stateHome := t.TempDir()
			t.Setenv("XDG_STATE_HOME", stateHome)
			t.Setenv("TMPDIR", t.TempDir())
			member := stopHookMember(t)
			member.Kind = "opencode"
			member.Args = []string{"--standalone"}
			harness.Wire(member, "demo", harness.Here{Bin: "/usr/bin/hergy", StateDir: filepath.Join(stateHome, "hergy")})
			driver, old, commands := rexClaudeFixture(t, member, replace)
			var attempt runningstate.RexAttempt
			var err error
			if replace {
				var pane name.PaneID
				pane, err = driver.ReplaceBlock(name.PaneID(old.BlockID), member, false)
				if err == nil {
					attempt, err = driver.placement(pane)
				}
			} else {
				attempt, err = driver.startRex(member, "", "", "", 0)
			}
			if err != nil {
				t.Fatal(err)
			}
			want := []string{"__rex-opencode", filepath.Join(stateHome, "hergy"), attempt.ID, "--standalone"}
			if len(*commands) != 1 || len((*commands)[0]) == 0 || !slices.Equal((*commands)[0][1:], want) {
				t.Fatalf("Rex start arguments = %q, want launcher followed by %q", *commands, want)
			}
		})
	}
}

func TestHerdrOpenCodeKeepsOriginalLaunch(t *testing.T) {
	member := stopHookMember(t)
	member.Kind = "opencode"
	member.Args = []string{"--standalone"}
	member.Env = map[string]string{"GY_ACTOR": "demo-lead"}
	stateDir := t.TempDir()
	harness.Wire(member, "demo", harness.Here{Bin: "/usr/bin/hergy", StateDir: stateDir})
	port := &stopHookPort{}
	if err := herdr.New(port).Start(member, "pane", 5000); err != nil {
		t.Fatal(err)
	}
	want := []string{"agent", "start", "demo-lead", "--kind", "opencode", "--pane", "pane", "--timeout", "5000", "--", "--standalone"}
	if !slices.Equal(port.args, want) {
		t.Fatalf("herdr start arguments = %q, want %q", port.args, want)
	}
	env := member.PaneEnv()
	if len(env) != 5 || env["GY_ACTOR"] != "demo-lead" || env["HERGY_TEAM"] != "demo" ||
		env["HERGY_MEMBER"] != "lead" || env["HERGY_BIN"] != "/usr/bin/hergy" || env[harness.EnvConfigContent] == "" {
		t.Fatal("herdr OpenCode did not keep the original environment")
	}
}
