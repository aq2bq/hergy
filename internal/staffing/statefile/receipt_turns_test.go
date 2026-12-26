package statefile_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/statefile"
	v017 "github.com/aq2bq/hergy/internal/staffing/statefile/internal/v017"
)

func TestConfirmedReceiptTurnDestinationsSurviveMixedWriters(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	store, err := statefile.Open()
	requireWire(t, err)
	teamInstance, input := testName(t), testLaunch(t)
	gen, err := store.Begin(teamInstance, input)
	requireWire(t, err)

	start := func(label string, turns ...string) staffing.MemberStart {
		t.Helper()
		member, err := domainname.ParseMemberName(label)
		requireWire(t, err)
		target, err := teamInstance.Member(member)
		requireWire(t, err)
		return staffing.MemberStart{Name: target, Short: member.Short(), Prompt: "A template with no turns segment.", Turns: turns}
	}
	starts := []staffing.MemberStart{start("lead", "builder", "human", "reviewer"), start("builder")}
	window, err := rexid.ParseWindow(legacyWindow)
	requireWire(t, err)
	block, err := rexid.ParseBlock(legacyBlock)
	requireWire(t, err)
	for _, start := range starts {
		attempt, err := store.NewRexAttempt(teamInstance, gen, start.Name.String(), agentkind.FromProfile("codex"))
		requireWire(t, err)
		requireWire(t, store.PlaceRexAttempt(teamInstance, gen, attempt, window, block))
		agent, ok := requireState(t, store, teamInstance).Staffing().Agent(start.Name.String())
		if !ok {
			t.Fatal("prompt has no placed agent")
		}
		prompt := staffing.PromptInput{Agent: agent.Ref, Operation: staffing.PromptInitial, Body: start.Prompt,
			Short: start.Short.String(), Command: "up", Start: "args", Env: "env", Executable: "/bin/hergy", Lang: "en",
			TurnDestinations: append([]string{}, start.Turns...)}
		requireWire(t, store.RecordPromptResult(teamInstance, prompt, staffing.ReceiptConfirmed, input.StartedAt))
	}
	check := func(wantLead, wantBuilder []string) {
		t.Helper()
		receipts := requireState(t, store, teamInstance).Staffing().ReceivedPrompts()
		if len(receipts) != 2 || receipts[0].Input.Agent.Member.Name != "demo-lead" || !reflect.DeepEqual(receipts[0].Input.TurnDestinations, wantLead) ||
			receipts[1].Input.Agent.Member.Name != "demo-builder" || !reflect.DeepEqual(receipts[1].Input.TurnDestinations, wantBuilder) {
			t.Fatalf("receipts after round trip = %+v", receipts)
		}
	}
	check(starts[0].Turns, []string{})
	raw, err := os.ReadFile(store.Path(teamInstance))
	requireWire(t, err)
	var wire struct {
		Staffing map[string]json.RawMessage   `json:"staffing"`
		Members  []map[string]json.RawMessage `json:"Members"`
	}
	requireWire(t, json.Unmarshal(raw, &wire))
	var destinations map[string][]map[string]string
	requireWire(t, json.Unmarshal(wire.Staffing["receipt_turn_destinations"], &destinations))
	expected := map[string][]map[string]string{
		"demo-lead":    {{"kind": "member", "name": "builder"}, {"kind": "human"}, {"kind": "member", "name": "reviewer"}},
		"demo-builder": {},
	}
	if !reflect.DeepEqual(destinations, expected) || len(wire.Members) != 2 || len(wire.Members[0]) != 10 {
		t.Fatalf("receipt destinations = %+v, legacy members = %+v", destinations, wire.Members)
	}

	old := v017.At(filepath.Dir(store.Path(teamInstance)))
	previous, exists, err := old.Read(teamInstance)
	requireWire(t, err)
	if !exists || len(previous.Members()) != 2 || previous.Members()[0].Prompt != starts[0].Prompt {
		t.Fatalf("old reader lost confirmed prompts: %+v", previous.Members())
	}
	requireWire(t, old.Publish(teamInstance, previous.Generation()))
	check(nil, nil)

	agent, ok := requireState(t, store, teamInstance).Staffing().Agent(starts[0].Name.String())
	if !ok {
		t.Fatal("old write-back lost the placed agent")
	}
	resend := staffing.PromptInput{Agent: agent.Ref, Operation: staffing.PromptResend, Body: starts[0].Prompt,
		Short: starts[0].Short.String(), Command: "reprompt", TurnDestinations: []string{}}
	requireWire(t, store.RecordPromptResult(teamInstance, resend, staffing.ReceiptConfirmed, input.StartedAt))
	check([]string{}, nil)
}
