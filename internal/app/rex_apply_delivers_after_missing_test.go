package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/staffing/statefile/sessionlog"
	"github.com/aq2bq/hergy/internal/turntaking"
)

func TestRexApplyRestoresDeliveryAndKeepsPreviousConversationHistory(t *testing.T) {
	f := newTurnsFixture(t)
	newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeamWithLegacyReceipts(t, env)
	run := teamState(t, "demo")
	old, found := run.Staffing().Agent("demo-lead")
	if !found {
		t.Fatal("lead has no registered invocation")
	}
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	block, err := rexid.ParseBlock(string(old.Ref.Pane))
	if err != nil {
		t.Fatal(err)
	}
	const conversation = "previous-lead-conversation"
	if changed, err := store.ObserveRexTurn(run.Name(), run.Generation().String(), old.Ref.Member.Name, string(old.Ref.ID), old.Kind.String(), block, conversation); err != nil || !changed {
		t.Fatalf("record lead conversation: changed %t, error %v", changed, err)
	}
	run = teamState(t, "demo")
	driver, err := rexdriver.OpenLaunch(t.Context(), run.Staffing())
	if err != nil {
		t.Fatal(err)
	}
	f.w.terminal, f.w.generation = driver, run.Generation()
	f.now = fixedOpsTime().Add(time.Minute)
	leadReading, err := driver.Lookup(name.PaneID(old.Ref.Pane))
	if err != nil {
		t.Fatal(err)
	}
	recorder := sessionRecorder(func() sessionlog.Run {
		return sessionlog.Run{Instance: run.Name(), Generation: run.Generation(), Project: run.Launch().Project}
	}, func() time.Time { return f.now }, func(message string) { t.Error(message) })
	if recorder == nil {
		t.Fatal("session history unavailable")
	}
	recorder.Watch(func() ([]sessionlog.LiveAgent, bool) {
		return []sessionlog.LiveAgent{{Agent: leadReading}}, true
	})

	checkHistory := func() {
		t.Helper()
		history, err := recorder.Log.ResumeSessions(run.Name(), run.Launch().Project)
		if err != nil || !slices.ContainsFunc(history.Previous["demo-lead"], func(ref sessionlog.SessionID) bool {
			return ref.Value == conversation
		}) {
			t.Fatalf("missing previous conversation in history: %+v, %v", history.Previous, err)
		}
	}
	checkHistory()

	if _, err := f.w.prepareTurnModel(run.Staffing(), f.now); err != nil {
		t.Fatal(err)
	}
	const body = "Keep this delivery through the new invocation."
	team := f.w.watch.Instance()
	lead := team.NamedMember("lead")
	if team.RecordLegacyTell("builder", "lead", body, f.now, recovery.RestoreHeldTell(old.Ref)) == nil {
		t.Fatal("fixture did not box the handoff")
	}
	box := lead.Box()
	if len(box) != 1 || len(team.Record().Handoffs) != 1 {
		t.Fatal("fixture did not create both a box and a handoff")
	}
	if err := os.Remove(filepath.Join(root, block.String())); err != nil {
		t.Fatal(err)
	}

	result, err := Apply(t.Context(), ApplyInput{Env: env, Timeout: 2000, Now: func() time.Time { return f.now },
		Selection: staffing.ApplySelectionInput{Policy: staffing.RequireWholeSelection, Names: []string{"demo-lead"}}})
	if err != nil || result.FinalError != nil {
		t.Fatalf("apply: %v, remainder %v", err, result.FinalError)
	}
	current := teamState(t, "demo")
	fresh, found := current.Staffing().Agent("demo-lead")
	if !found || fresh.Ref.Member != old.Ref.Member || fresh.Ref.ID == old.Ref.ID || fresh.Ref.Pane == old.Ref.Pane ||
		fresh.Conversation.Active() != "" || fresh.Conversation.RexRecorded() != "" {
		t.Fatalf("new invocation = %+v, old = %+v", fresh, old)
	}
	if _, err := f.w.prepareTurnModel(current.Staffing(), f.now); err != nil {
		t.Fatal(err)
	}
	if lead != team.NamedMember("lead") || lead.Agent().Ref() != fresh.Ref || len(lead.Box()) != 1 || len(team.Record().Handoffs) != 1 {
		t.Fatal("new invocation lost its member's box or handoff")
	}
	batch := readBoxDelivery(t, team, fresh.Ref, f.now)
	f.w.effects(nil).Deliver(batch, "")
	var sent struct {
		Block string `json:"Block"`
		Text  string `json:"Text"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, "last-prompt.json"))), &sent); err != nil {
		t.Fatal(err)
	}
	handoffs := team.Record().Handoffs
	if sent.Block != string(fresh.Ref.Pane) || !strings.Contains(sent.Text, body) ||
		len(handoffs) != 1 || handoffs[0].Message == nil || handoffs[0].Message.Text != body ||
		handoffs[0].Message.State != turntaking.Delivered || team.DisplayReading().Holder != "lead" {
		t.Fatalf("handoff went to the wrong invocation: %+v, holder %s", sent, team.DisplayReading().Holder)
	}

	checkHistory()
}
