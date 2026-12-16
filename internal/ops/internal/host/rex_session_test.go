package host

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
)

const (
	newSessionID = "session:11111111-1111-7111-8111-111111111111"
	newBlockID   = "block:22222222-2222-7222-8222-222222222222"
)

func TestNewRexSessionUsesSelectedServerAndReturnsChildFailure(t *testing.T) {
	ctx := t.Context()
	req := RexSessionRequest{Label: "test", Server: "lab", Dir: "/remote/project with spaces", Command: []string{"hergy", "up", "demo", "--as", "work", "--resume", "--timeout", "5000"}}
	steps := []struct {
		args []string
		out  string
		err  error
	}{
		{[]string{"ls", "--json"}, `{"sessions":[{"label":"test-other"}]}`, nil},
		{append([]string{"new", "test", "--keep-open", "--json", "--interactive", "--cwd", req.Dir, "--"}, req.Command...), `{"session_id":"` + newSessionID + `","initial_windows":[{"block_ids":["` + newBlockID + `"]}]}`, nil},
		{[]string{"wait", "--json", "-s", newSessionID, newBlockID}, `{"exit_code":23,"error":"exit status 23"}`, errors.New("rex wait: exit status 23")},
		{[]string{"capture", "-s", newSessionID, "-b", newBlockID, "--trim", "--unwrap"}, "child failed\n", nil},
		{[]string{"kill", newSessionID}, "", nil},
	}
	calls := 0
	output := ""
	req.Output = func(screen string, failed bool) {
		if calls != 4 || !failed {
			t.Fatalf("child failed = %t, output after %d Rex calls", failed, calls)
		}
		output = screen
	}
	run := func(_ context.Context, input []byte, args ...string) ([]byte, error) {
		if calls == len(steps) {
			t.Fatalf("extra Rex call: %q", args)
		}
		step := steps[calls]
		calls++
		want := append([]string{"-S", "lab"}, step.args...)
		if !slices.Equal(args, want) || len(input) != 0 {
			t.Fatalf("call %d: %q, want %q", calls, args, want)
		}
		return []byte(step.out), step.err
	}
	result, err := startRexSession(ctx, run, req, nil)
	if err != nil || calls != len(steps) || result.ExitCode != 23 || output != "child failed\n" {
		t.Fatalf("result = %+v, err = %v, calls = %d", result, err, calls)
	}
}

func TestNewRexSessionRejectsDuplicateBeforeCreation(t *testing.T) {
	calls := 0
	run := func(_ context.Context, _ []byte, args ...string) ([]byte, error) {
		calls++
		if !slices.Equal(args, []string{"ls", "--json"}) {
			t.Fatalf("unexpected Rex call: %q", args)
		}
		return []byte(`{"sessions":[{"label":"test"}]}`), nil
	}
	_, err := startRexSession(t.Context(), run, RexSessionRequest{Label: "test"}, func() error {
		t.Fatal("local preflight ran for a duplicate label")
		return nil
	})
	if !errors.Is(err, ErrRexSessionTaken) || calls != 1 {
		t.Fatalf("duplicate = %v, calls = %d", err, calls)
	}
}

func TestNewRexSessionChecksLocalTeamBeforeCreation(t *testing.T) {
	want := errors.New("missing team definition")
	run := func(_ context.Context, _ []byte, args ...string) ([]byte, error) {
		if !slices.Equal(args, []string{"ls", "--json"}) {
			t.Fatalf("preflight failure mutated Rex: %q", args)
		}
		return []byte(`{"sessions":[]}`), nil
	}
	_, err := startRexSession(t.Context(), run, RexSessionRequest{Label: "test"}, func() error { return want })
	if !errors.Is(err, want) {
		t.Fatalf("preflight failure: %v", err)
	}
}

func TestRexDiscoveryDistinguishesRemovedSessionFromUnreadableSession(t *testing.T) {
	id, err := rexid.ParseSession(newSessionID)
	if err != nil {
		t.Fatal(err)
	}
	viewErr := errors.New("session view failed")
	for _, tc := range []struct {
		name, list string
		want       error
	}{
		{"removed after launch failure", `{"sessions":[]}`, nil},
		{"still exists", `{"sessions":[{"session_id":"` + newSessionID + `","label":"test"}]}`, viewErr},
		{"inventory unreadable", `{}`, viewErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := func(_ context.Context, _ []byte, args ...string) ([]byte, error) {
				switch {
				case slices.Equal(args, []string{"api", "call", "-s", newSessionID, "session.view"}):
					return nil, viewErr
				case slices.Equal(args, []string{"ls", "--json"}):
					return []byte(tc.list), nil
				default:
					t.Fatalf("unexpected Rex call: %q", args)
					return nil, nil
				}
			}
			view, err := readRexViewForDiscovery(t.Context(), run, id)
			if !errors.Is(err, tc.want) || err == nil && view.Session != newSessionID {
				t.Fatalf("view = %+v, error = %v, want %v", view, err, tc.want)
			}
		})
	}
}
