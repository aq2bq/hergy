package rexdriver

import (
	"path/filepath"
	"slices"
	"testing"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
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
			member.Kind = agentkind.FromProfile("opencode")
			member.Args = []string{"--standalone"}
			staffingrex.WireStart(member, "demo", harness.Here{Bin: "/usr/bin/hergy", StateDir: filepath.Join(stateHome, "hergy")})
			driver, old, commands := rexClaudeFixture(t, member, replace)
			var attempt staffingfile.RexAttempt
			var err error
			if replace {
				var pane name.PaneID
				pane, err = driver.ReplaceBlock(name.PaneID(old.BlockID), "", member, false)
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
