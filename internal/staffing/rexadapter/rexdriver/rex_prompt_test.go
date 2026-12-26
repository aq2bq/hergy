package rexdriver

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/rexclient/rexid"

	"github.com/aq2bq/hergy/internal/rexclient"
)

func TestRexReceiptRetainsAWorkingTransitionAfterDone(t *testing.T) {
	// The subscription reports receipt even when a later status poll already
	// sees done, so there is no follow-up poll or second Enter in the caller.
	if err := rexReceipt([]byte("hergy:submitted\nhergy:received\n"), nil); err != nil {
		t.Fatal(err)
	}
	ambiguous := errors.New("disconnected after input")
	if err := rexReceipt([]byte("hergy:submitted\n"), ambiguous); !staffingrex.Is(err, staffingrex.Unconfirmed) {
		t.Fatalf("input after disconnect must remain unconfirmed: %v", err)
	}
	if err := rexReceipt(nil, ambiguous); !errors.Is(err, ambiguous) || staffingrex.Is(err, staffingrex.Unconfirmed) {
		t.Fatalf("lost the pre-input failure: %v", err)
	}
	_, err := rexclient.SubmitPrompt(t.Context(), rexclient.PromptInput{},
		func(_ context.Context, _ []byte, args ...string) ([]byte, error) {
			program := args[len(args)-1]
			subscribe, paste := strings.Index(program, `rex.on("terminal.program_status_changed"`), strings.Index(program, `input("paste"`)
			if subscribe < 0 || paste < subscribe {
				t.Fatal("input must be registered after the subscription")
			}
			return nil, nil
		})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRexStatusMatchesProcessAndDoesNotHideBlockingChildren(t *testing.T) {
	at := time.Unix(100, 0)
	owner := rexProcessIdentity{PID: 42, Name: "codex"}
	reports := []rexStatus{
		{status: rexclient.StatusWorking, State: "working", App: agentkind.ReadRexName("codex"), Owner: rexProcessIdentity{PID: 42, Name: "zsh"}, Updated: at.Add(time.Second)},
		{status: rexclient.StatusBlocked, State: "blocked", App: agentkind.ReadRexName("codex"), Owner: owner, Updated: at},
		{status: rexclient.StatusIdle, State: "idle", App: agentkind.ReadRexName("codex"), Owner: owner, Updated: at.Add(time.Second)},
	}
	if got := matchRexStatus(rexProcess{Foreground: owner}, reports, agentkind.FromProfile("codex")).State; got != "blocked" {
		t.Fatalf("startup question hidden by idle report: %s", got)
	}
	if got := matchRexStatus(rexProcess{Foreground: rexProcessIdentity{PID: 7, Name: "codex"}}, reports, agentkind.FromProfile("codex")).State; got != "" {
		t.Fatalf("other process inherited status: %s", got)
	}
}

func TestRexReceiptAcceptsSubmissionToWorkingAgent(t *testing.T) {
	// The agent was already working when Rex submitted the input, so there
	// is no new working transition to confirm.
	out := []byte("hergy:submitted\nhergy:sent\n")
	if err := rexReceipt(out, nil); err != nil {
		t.Fatalf("submission to a working agent: %v", err)
	}
}

func TestRexReceiptClassifiesRefusalBeforeSubmission(t *testing.T) {
	raw := errors.New("rex do: listening: 1 handler; exit status 3")
	for _, marker := range []string{"hergy:blocked", "hergy:not-ready"} {
		err := rexReceipt([]byte(marker+"\n"), raw)
		if !staffingrex.Is(err, staffingrex.NotReady) || strings.Contains(err.Error(), "rex do:") {
			t.Errorf("%s: expected a terminal refusal, got %v", marker, err)
		}
	}
}

func TestAgyStatusAndPromptUseAntigravity(t *testing.T) {
	member := stopHookMember(t)
	member.Kind = agentkind.FromProfile("agy")
	r, _, _ := rexClaudeFixture(t, member, false)
	a, err := r.startRex(member, "", "", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	baseRun := r.run
	r.run = func(ctx context.Context, in []byte, args ...string) ([]byte, error) {
		switch args[0] {
		case "block":
			switch args[len(args)-1] {
			case "process":
				return []byte(`{"foreground":{"pid":42,"name":"agy"}}`), nil
			case "program_status":
				return []byte(`{"records":[
					{"state":"blocked","app":"antigravity","owner":{"pid":7,"name":"agy"}},
					{"state":"blocked","app":"other","owner":{"pid":42,"name":"agy"}},
					{"state":"idle","app":"antigravity","owner":{"pid":42,"name":"agy"}}
				]}`), nil
			}
		case "do":
			var input struct {
				App string `json:"App"`
			}
			if err := json.Unmarshal(in, &input); err != nil {
				t.Fatal(err)
			}
			if input.App != "antigravity" {
				t.Errorf("prompt app = %q, want antigravity", input.App)
			}
			return []byte("hergy:received"), nil
		}
		return baseRun(ctx, in, args...)
	}
	r.query = queryFromCommands(r.run)
	block := name.PaneID(a.BlockID)
	parsed, err := rexid.ParseBlock(a.BlockID)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := r.readiness(parsed, agentkind.FromProfile("agy")); err != nil || got != rexclient.StatusIdle {
		t.Errorf("readiness = %v, %v, want idle", got, err)
	}
	if err := r.ConfirmPrompt(block, "hello"); err != nil {
		t.Fatal(err)
	}
}

func TestRexStatusMatchesArgv0AfterTheExecutableIsRenamed(t *testing.T) {
	var proc rexProcess
	if err := json.Unmarshal([]byte(`{"foreground":{"pid":42,"name":"agy.1797998886847425000.old","argv0":"/fixture/bin/agy"}}`), &proc); err != nil {
		t.Fatal(err)
	}
	at := time.Unix(100, 0)
	for _, tc := range []struct {
		name        string
		pid         int
		owner, want string
	}{
		{"renamed executable", 42, "agy", "idle"},
		{"reported process name", 42, "agy.1797998886847425000.old", "idle"},
		{"different PID", 43, "agy", ""},
		{"different name", 42, "other", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report := rexStatus{status: rexclient.StatusIdle, State: "idle", App: agentkind.ReadRexName("antigravity"), Updated: at, Owner: rexProcessIdentity{PID: tc.pid, Name: tc.owner}}
			if got := matchRexStatus(proc, []rexStatus{report}, agentkind.FromProfile("agy")).State; got != tc.want {
				t.Fatalf("matched status = %q, want %q", got, tc.want)
			}
		})
	}
}
