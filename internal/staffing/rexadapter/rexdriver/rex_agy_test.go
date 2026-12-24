package rexdriver

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
)

func TestRexAgyFailedStartDiscardsTheAttemptAndItsFiles(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
		err  error
	}{
		{name: "refused", err: errors.New("placement refused")},
		{name: "reply lost", err: context.DeadlineExceeded},
		{name: "reply unreadable", raw: "{"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			t.Setenv("TMPDIR", t.TempDir())
			member := stopHookMember(t)
			member.Kind = agentkind.FromProfile("agy")
			member.Args = nil
			staffingrex.WireStart(member, "demo", harness.Here{})
			r, _, _ := rexClaudeFixture(t, member, false)
			var workspace, envFile string
			r.run = func(_ context.Context, _ []byte, args ...string) ([]byte, error) {
				i := slices.Index(args, "--add-dir")
				if args[0] != "run" || i < 0 || i+1 == len(args) {
					t.Fatalf("unexpected Rex request: %q", args)
				}
				workspace = args[i+1]
				shellArg := slices.Index(args, "hergy-rex")
				if shellArg < 0 || shellArg+1 == len(args) {
					t.Fatalf("missing environment file in %q", args)
				}
				envFile = args[shellArg+1]
				if _, err := os.Stat(envFile); err != nil {
					t.Fatalf("Rex got argv before the environment file existed: %v", err)
				}
				if _, err := os.Stat(filepath.Join(workspace, ".agents", "hooks.json")); err != nil {
					t.Fatalf("Rex got argv before the hook existed: %v", err)
				}
				return []byte(tc.raw), tc.err
			}
			a, err := r.startRex(member, "", "", "", 0)
			if err == nil {
				t.Fatal("start succeeded without a valid placement")
			}
			for _, path := range []string{workspace, envFile} {
				if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("failed start retained %q: %v", filepath.Base(path), err)
				}
			}
			state, _, err := r.store.Read(r.team)
			if err != nil {
				t.Fatal(err)
			}
			cur, kept := state.RexAttempt(a.Label)
			if kept {
				t.Fatalf("unexpected reservation after start: %+v", cur)
			}
		})
	}
}

func TestRexAgyStartupDistinguishesSigningInFromATrustQuestion(t *testing.T) {
	block, err := rexid.ParseBlock("block:01a27827-3a33-7c5c-b1d2-efc82d98023c")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		screen string
		want   rexclient.Status
	}{
		{"Welcome to the Antigravity CLI.\nSigning in...", rexclient.StatusAbsent},
		{"Trust this folder?", rexclient.StatusBlocked},
	} {
		t.Run(tc.screen, func(t *testing.T) {
			r := Rex{ctx: t.Context(), run: func(_ context.Context, _ []byte, args ...string) ([]byte, error) {
				switch args[0] {
				case "capture":
					return []byte(tc.screen), nil
				case "block":
					switch args[len(args)-1] {
					case "process":
						return []byte(`{"foreground":{"pid":42,"name":"agy"}}`), nil
					case "program_status":
						return []byte(`{"records":[{"state":"blocked","app":"antigravity","owner":{"pid":42,"name":"agy"}}]}`), nil
					}
				}
				t.Fatalf("unexpected Rex request: %q", args)
				return nil, nil
			}}
			r.query = queryFromCommands(r.run)
			if got, err := r.readiness(block, agentkind.FromProfile("agy")); err != nil || got != tc.want {
				t.Fatalf("readiness = %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}
