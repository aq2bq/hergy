package ops

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/ops/internal/host"
	"github.com/aq2bq/hergy/internal/ops/internal/turns"
	"github.com/aq2bq/hergy/internal/ops/teststate"
)

func TestWatcherTreatsAnInvalidOrphanAsAnAbsentRecipient(t *testing.T) {
	for _, operation := range []string{"ask", "deliver"} {
		t.Run(operation, func(t *testing.T) {
			f := newTurnsFixture(t)
			f.w.state.Holder = "1"
			f.w.state.Asked = map[string]turns.Question{"1": {At: f.now}}
			// The watcher has no Rex driver. An invalid name must be rejected
			// before any attempt to use the driver.
			action := turns.Action{To: "1", From: "lead"}
			if operation == "ask" {
				f.w.ask(action, "")
			} else {
				f.w.deliver(action, "")
			}
			if f.w.state.Holder != turns.Human {
				t.Fatalf("holder=%q", f.w.state.Holder)
			}
			if operation == "ask" {
				if _, asked := f.w.state.Asked["1"]; asked {
					t.Fatal("left the missing recipient asked")
				}
			}
		})
	}
}

func TestWatcherConfirmedRexDelivery(t *testing.T) {
	f := newTurnsFixture(t)
	newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	startRexTestTeam(t, serveEnv(t), "demo")
	run := teamState(t, "demo")
	driver, err := host.Open(t.Context(), run)
	if err != nil {
		t.Fatal(err)
	}
	f.w.terminal = driver
	action := turns.Action{From: "builder", To: "lead", Messages: []turns.Message{{From: "builder", Text: "The outline is ready."}}}
	before := calls(t, filepath.Join(root, "calls"))
	f.w.state.Holder = "lead"
	f.w.deliver(action, "")
	var sent struct {
		Block, Text string
		Wait        bool
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, "last-prompt.json"))), &sent); err != nil {
		t.Fatal(err)
	}
	lead, ok := run.RexAttempt("demo-lead")
	if !ok || sent.Block != lead.BlockID || !sent.Wait || !strings.Contains(sent.Text, "The outline is ready.") ||
		f.w.state.Holder != "lead" {
		t.Fatalf("confirmed delivery = %+v; holder = %q", sent, f.w.state.Holder)
	}
	writeFile(t, filepath.Join(root, "no-receipt-demo-lead"), "")
	f.w.deliver(action, "")
	if f.w.state.Holder != turns.Human || f.w.state.Why != turns.WhyUndelivered {
		t.Fatalf("unconfirmed delivery: holder = %q, why = %q", f.w.state.Holder, f.w.state.Why)
	}
	if got := strings.TrimPrefix(calls(t, filepath.Join(root, "calls")), before); got != "prompt demo-lead\nprompt demo-lead\n" {
		t.Fatalf("confirmation attempts = %q", got)
	}
	f.w.state.Holder = "lead"
	f.w.state.Asked = map[string]turns.Question{"lead": {At: f.now}}
	f.w.ask(turns.Action{To: "lead", Candidates: []string{"builder"}}, "")
	if f.w.state.Holder != turns.Human || len(f.w.state.Asked) != 0 {
		t.Fatalf("unconfirmed question stayed open: %+v", f.w.state)
	}

}
