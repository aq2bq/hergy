package rexdriver

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/staffing"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/domain/place"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/rexclient/rexid"
)

const claudeStopCommand = "'/opt/hergy bin/hergy' 'turn-done' 'demo' 'lead'"

func TestRexClaudeStopCarriesInvocation(t *testing.T) {
	for _, method := range []string{"startRex", "ReplaceBlock", "profile settings"} {
		t.Run(method, func(t *testing.T) {
			stateHome := filepath.Join(t.TempDir(), "state with ' quote")
			t.Setenv("XDG_STATE_HOME", stateHome)
			t.Setenv("TMPDIR", t.TempDir())
			member := stopHookMember(t)
			if method == "profile settings" {
				member.Args = []string{"--settings", "personal-settings.json"}
				staffingrex.WireStart(member, "demo", harness.Here{Bin: "/opt/hergy bin/hergy"})
			}
			driver, old, commands := rexClaudeFixture(t, member, method == "ReplaceBlock")
			var current staffingfile.RexAttempt
			if method == "ReplaceBlock" {
				pane, err := driver.ReplaceBlock(name.PaneID(old.BlockID), "", member, false)
				if err != nil {
					t.Fatal(err)
				}
				current, err = driver.placement(pane)
				if err != nil {
					t.Fatal(err)
				}
				if current.ID == old.ID {
					t.Fatal("replacement reused the closed attempt")
				}
			} else {
				var err error
				current, err = driver.startRex(member, "", "", "", 0)
				if err != nil {
					t.Fatal(err)
				}
			}
			if len(*commands) != 1 {
				t.Fatalf("Rex started %d commands, want 1", len(*commands))
			}
			command := (*commands)[0]
			if method == "profile settings" {
				if want := slices.Concat([]string{"claude"}, member.Args); !slices.Equal(command, want) {
					t.Fatalf("profile command = %q, want %q", command, want)
				}
				return
			}
			want := fmt.Sprintf("'/usr/bin/env' 'HERGY_REX_GENERATION=%s' 'HERGY_REX_ATTEMPT=%s' 'XDG_STATE_HOME=%s' %s",
				driver.generation.String(), current.ID, strings.ReplaceAll(stateHome, "'", `'\''`), claudeStopCommand)
			if got := readStopCommand(t, command); got != want {
				t.Errorf("Rex Stop = %q, want %q", got, want)
			}
			if got := readStopCommand(t, member.Signal.Args); got != claudeStopCommand {
				t.Errorf("Rex changed the original Stop command: %q", got)
			}
		})
	}
}

func stopHookMember(t *testing.T) *staffing.MemberStart {
	t.Helper()
	teamInstance, _ := name.ParseInstanceName("demo")
	short, _ := name.ParseMemberName("lead")
	full, _ := teamInstance.Member(short)
	member := &staffing.MemberStart{Kind: agentkind.FromProfile("claude"), Name: full, Short: short.Short(), Cwd: t.TempDir()}
	staffingrex.WireStart(member, "demo", harness.Here{Bin: "/opt/hergy bin/hergy"})
	return member
}

func readStopCommand(t *testing.T, args []string) string {
	t.Helper()
	i := slices.Index(args, "--settings")
	if i == -1 || i+1 >= len(args) {
		t.Fatalf("missing --settings in %q", args)
	}
	var settings struct {
		Hooks struct {
			Stop []struct {
				Hooks []struct {
					Command string `json:"Command"`
				} `json:"Hooks"`
			} `json:"Stop"`
		} `json:"Hooks"`
	}
	if err := json.Unmarshal([]byte(args[i+1]), &settings); err != nil {
		t.Fatal(err)
	}
	if len(settings.Hooks.Stop) != 1 || len(settings.Hooks.Stop[0].Hooks) != 1 {
		t.Fatalf("unexpected Stop settings: %s", args[i+1])
	}
	return settings.Hooks.Stop[0].Hooks[0].Command
}

func rexClaudeFixture(t *testing.T, member *staffing.MemberStart, replacement bool) (*Rex, staffingfile.RexAttempt, *[][]string) {
	t.Helper()
	store := staffingfile.At(t.TempDir())
	project, err := place.NewProject(member.Cwd)
	if err != nil {
		t.Fatal(err)
	}
	teamInstance, _ := name.ParseInstanceName("demo")
	def, _ := name.ParseTemplateName("demo")
	session, _ := rexid.ParseSession("session:01a27827-3a32-7de2-8311-7bab3356b0bd")
	window, _ := rexid.ParseWindow("window:01a27827-3a5c-74e5-a45d-90b85942a5e0")
	first, _ := rexid.ParseBlock("block:01a27827-3a33-7c5c-b1d2-efc82d98023c")
	second, _ := rexid.ParseBlock("block:01a27827-3a34-7c5c-b1d2-efc82d98023c")
	gen, err := store.Reserve(teamInstance, staffingfile.LaunchInputs{Template: def, Project: project, TeamYAML: project,
		Workspace: staffingfile.Workspace{ID: session.String()}}, "", staffing.LaunchDown{})
	if err != nil {
		t.Fatal(err)
	}
	viewBlock := first
	var commands [][]string
	driver := &Rex{ctx: t.Context(), run: func(_ context.Context, _ []byte, args ...string) ([]byte, error) {
		switch {
		case slices.Equal(args, []string{"api", "call", "-s", session.String(), "session.view"}):
			return []byte(fmt.Sprintf(`{"session_id":%q,"windows":[{"window_id":%q,"layers":[{"blocks":[{"block_id":%q,"label":"demo-lead"}]}]}]}`, session.String(), window.String(), viewBlock.String())), nil
		case slices.Equal(args, []string{"block", "call", "-s", session.String(), "-b", first.String(), "process"}):
			return []byte(`{"last_exit":{"exit_code":0}}`), nil
		case slices.Equal(args, []string{"api", "call", "-s", session.String(), "block.close", "-"}):
			return []byte(`{}`), nil
		case args[0] == "run":
			i := slices.Index(args, "--")
			if i < 0 || i+6 >= len(args) {
				t.Fatalf("missing in-pane command in Rex argv: %q", args)
			}
			commands = append(commands, args[i+6:])
			viewBlock = second
			return []byte(fmt.Sprintf(`{"window_id":%q,"block_ids":[%q]}`, window.String(), second.String())), nil
		default:
			t.Fatalf("unexpected Rex call: %q", args)
			return nil, nil
		}
	}}
	driver.query = queryFromCommands(driver.run)
	driver.bind(teamInstance, gen, session, store)
	var old staffingfile.RexAttempt
	if replacement {
		old, err = store.NewRexAttempt(teamInstance, gen, member.Name.String(), agentkind.FromProfile("claude"))
		if err != nil {
			t.Fatal(err)
		}
		if err := store.PlaceRexAttempt(teamInstance, gen, old, window, first); err != nil {
			t.Fatal(err)
		}
		old.BlockID = first.String()
	}
	return driver, old, &commands
}
