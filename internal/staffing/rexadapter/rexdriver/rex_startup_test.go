package rexdriver

import (
	"context"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
)

func TestRexOpenCodeStartupWaitsForTheComposerModel(t *testing.T) {
	block, err := rexid.ParseBlock("block:01a27827-3a33-7c5c-b1d2-efc82d98023c")
	if err != nil {
		t.Fatal(err)
	}
	state, model := "idle", ""
	r := Rex{ctx: t.Context(), run: func(_ context.Context, _ []byte, args ...string) ([]byte, error) {
		switch args[0] {
		case "capture":
			return []byte("   ┃  Ask anything…\n   ┃" + model + "\n   ╹▀▀▀\n"), nil
		case "block":
			switch args[len(args)-1] {
			case "process":
				return []byte(`{"foreground":{"pid":1,"name":"opencode"}}`), nil
			case "program_status":
				return []byte(`{"records":[{"state":"` + state + `","app":"opencode","owner":{"pid":1,"name":"opencode"}}]}`), nil
			}
		}
		t.Fatalf("unexpected Rex request: %q", args)
		return nil, nil
	}}
	r.query = queryFromCommands(r.run)
	check := func(want rexclient.Status) {
		t.Helper()
		got, err := r.readiness(block, agentkind.FromProfile("opencode"))
		if err != nil || got != want {
			t.Fatalf("readiness with %q and model %q = %v, %v; want %v", state, model, got, err, want)
		}
	}
	check(rexclient.StatusAbsent) // The idle report is already present while the composer model is loading.
	model = "  Build · DeepSeek V4.1 Flash Free OpenCode"
	check(rexclient.StatusIdle)
	model = "  DeepSeek V4.1 Flash"
	check(rexclient.StatusIdle) // OpenCode omits the agent label in a narrow pane.
	model, state = "", "blocked"
	check(rexclient.StatusBlocked)
}
