package rexdriver

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"github.com/aq2bq/hergy/internal/statefile"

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
				App     string `json:"app"`
				Program string `json:"program"`
			}
			if err := json.Unmarshal(in, &input); err != nil {
				t.Fatal(err)
			}
			if input.App != "antigravity" || input.Program != "agy" {
				t.Errorf("prompt app/program = %q/%q, want antigravity/agy", input.App, input.Program)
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
	for _, tc := range []struct {
		name, kind, process, owner string
		pid                        int
		want                       string
	}{
		{"renamed agy", "agy", `{"pid":42,"name":"agy.1.old","argv0":"/fixture/bin/agy"}`, "agy", 42, "done"},
		{"reported process name", "agy", `{"pid":42,"name":"agy.1.old","argv0":"/fixture/bin/agy"}`, "agy.1.old", 42, "done"},
		{"deleted Codex executable", "codex", `{"pid":42,"name":"codex","path":null,"argv0":"/fixture/bin/codex"}`, "codex.1.old", 42, "done"},
		{"Codex name without argv0", "codex", `{"pid":42,"name":"codex"}`, "codex.1.old", 42, "done"},
		{"different PID", "codex", `{"pid":42,"name":"codex","argv0":"/fixture/bin/codex"}`, "codex.1.old", 43, ""},
		{"different program", "codex", `{"pid":42,"name":"zsh","argv0":"-zsh"}`, "codex.1.old", 42, ""},
		{"versioned Claude", "claude", `{"pid":42,"name":"2.1.355","argv0":"claude"}`, "2.1.354", 42, "done"},
		{"OpenCode owner matches argv0", "opencode", `{"pid":42,"name":"opencode-worker","argv0":"/fixture/bin/opencode"}`, "opencode", 42, "done"},
		{"OpenCode requires the owner's name", "opencode", `{"pid":42,"name":"opencode","argv0":"/fixture/bin/opencode"}`, "other", 42, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var proc rexProcess
			if err := json.Unmarshal([]byte(`{"foreground":`+tc.process+`}`), &proc); err != nil {
				t.Fatal(err)
			}
			kind := agentkind.FromProfile(tc.kind)
			app := kind.RexName()
			switch tc.kind {
			case "agy":
				app = agentkind.ReadRexName("antigravity")
			case "claude":
				app = agentkind.ReadRexName("claude-code")
			}
			report := rexStatus{status: rexclient.StatusDone, State: "done", App: app, Updated: time.Unix(100, 0),
				Owner: rexProcessIdentity{PID: tc.pid, Name: tc.owner}}
			if got := matchRexStatus(proc, []rexStatus{report}, kind).State; got != tc.want {
				t.Fatalf("matched status = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWatcherPromptRefusesInputWhenRexRechecksWorking(t *testing.T) {
	member := stopHookMember(t)
	r, a, _ := rexClaudeFixture(t, member, true)
	block := name.PaneID(a.BlockID)
	pastes := 0
	r.run = func(_ context.Context, in []byte, args ...string) ([]byte, error) {
		var input struct {
			RequireIdle bool `json:"require_idle"`
		}
		if args[0] != "do" {
			t.Fatalf("expected a prompt operation, got %q", args)
		}
		if err := json.Unmarshal(in, &input); err != nil {
			t.Fatal(err)
		}
		// The watcher saw idle, but the same foreground now reports working
		// on the status read within the Rex prompt operation.
		beforePaste, _, _ := strings.Cut(args[len(args)-1], `input("paste"`)
		if input.RequireIdle && strings.Contains(beforePaste, `if working and rex.args.require_idle then return refuse("hergy:working") end`) {
			return []byte("hergy:working\n"), errors.New("rex stopped before input")
		}
		pastes++
		return []byte("hergy:submitted\nhergy:sent\n"), nil
	}
	if err := r.ConfirmPrompt(block, "boxed reply"); !staffingrex.Is(err, staffingrex.NotReady) {
		t.Errorf("box delivery = %v, want refusal before input", err)
	}
	if err := r.PromptWait(block, "handoff question", 5000); !staffingrex.Is(err, staffingrex.NotReady) {
		t.Errorf("question = %v, want refusal before input", err)
	}
	if pastes != 0 {
		t.Errorf("watcher pasted %d times while the recipient was working", pastes)
	}
	if err := r.Prompt(block, "direct tell"); err != nil || pastes != 1 {
		t.Errorf("direct input = %v with %d pastes, want one paste", err, pastes)
	}
}

func TestWatcherPromptHoldsGenerationLockUntilReceipt(t *testing.T) {
	member := stopHookMember(t)
	r, a, _ := rexClaudeFixture(t, member, true)
	block := name.PaneID(a.BlockID)
	lockPath := filepath.Join(filepath.Dir(r.store.Path(r.team)), ".locks", r.team.String())
	r.run = func(_ context.Context, _ []byte, args ...string) ([]byte, error) {
		if args[0] != "do" {
			t.Fatalf("expected a prompt operation, got %q", args)
		}
		// A second writer tries to take the tell lock before Rex returns
		// the receipt for this prompt.
		other, err := statefile.TryLock(lockPath)
		if err != nil {
			t.Fatal(err)
		}
		if other != nil {
			_ = other.Close()
			t.Error("a concurrent tell could take the name lock before the watcher received its receipt")
		}
		return []byte("hergy:submitted\nhergy:received\n"), nil
	}
	if err := r.ConfirmPrompt(block, "boxed reply"); err != nil {
		t.Fatal(err)
	}
	if err := r.PromptWait(block, "handoff question", 5000); err != nil {
		t.Fatal(err)
	}
	free, err := statefile.TryLock(lockPath)
	if err != nil || free == nil {
		t.Fatalf("name lock did not become available after the watcher received its receipts: %v", err)
	}
	_ = free.Close()
}

func TestWatcherPromptRejectsMissingOrStaleGeneration(t *testing.T) {
	for _, missing := range []bool{true, false} {
		member := stopHookMember(t)
		r, a, _ := rexClaudeFixture(t, member, true)
		if missing {
			if err := r.store.EndGeneration(r.team, r.generation); err != nil {
				t.Fatal(err)
			}
		} else {
			r.generation = "previous"
		}
		r.run = func(_ context.Context, _ []byte, args ...string) ([]byte, error) {
			t.Fatalf("missing registration = %v: unexpected Rex prompt %q", missing, args)
			return nil, nil
		}
		r.query = queryFromCommands(r.run)
		err := r.ConfirmPrompt(name.PaneID(a.BlockID), "boxed reply")
		if !errors.Is(err, staffing.ErrRunChanged) {
			t.Fatalf("missing registration = %v: prompt error = %v, want changed run", missing, err)
		}
	}
}
