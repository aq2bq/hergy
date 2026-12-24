package statefile_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/statefile"
	v017 "github.com/aq2bq/hergy/internal/staffing/statefile/internal/v017"
)

func TestConfirmedReceiptTurnDestinationsSurviveMixedWriters(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	store, err := statefile.Open()
	requireWire(t, err)
	team, input := testName(t), testLaunch(t)
	gen, err := store.Begin(team, input)
	requireWire(t, err)

	start := func(label string, turns ...string) staffing.MemberStart {
		t.Helper()
		member, err := domainname.ParseMemberName(label)
		requireWire(t, err)
		target, err := team.Member(member)
		requireWire(t, err)
		return staffing.MemberStart{Name: target, Short: member.Short(), Prompt: "A template with no turns segment.", Turns: turns}
	}
	starts := []staffing.MemberStart{start("lead", "builder", "human", "reviewer"), start("builder")}
	confirmation := statefile.Confirmation{Command: "up", Now: func() time.Time { return input.StartedAt },
		Started: func(string) bool { return true }, CreatedPane: func(string) bool { return true }}
	requireWire(t, statefile.SaveConfirmedPrompts(team, gen, starts, confirmation))
	check := func(wantLead, wantBuilder []string) {
		t.Helper()
		receipts := requireState(t, store, team).Staffing().ReceivedPrompts()
		if len(receipts) != 2 || receipts[0].Name != "demo-lead" || !reflect.DeepEqual(receipts[0].TurnDestinations, wantLead) ||
			receipts[1].Name != "demo-builder" || !reflect.DeepEqual(receipts[1].TurnDestinations, wantBuilder) {
			t.Fatalf("receipts after round trip = %+v", receipts)
		}
	}
	check(starts[0].Turns, []string{})
	raw, err := os.ReadFile(store.Path(team))
	requireWire(t, err)
	var wire struct {
		Staffing map[string]json.RawMessage `json:"staffing"`
		Members  []map[string]json.RawMessage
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

	old := v017.At(filepath.Dir(store.Path(team)))
	previous, exists, err := old.Read(team)
	requireWire(t, err)
	if !exists || len(previous.Members()) != 2 || previous.Members()[0].Prompt != starts[0].Prompt {
		t.Fatalf("old reader lost confirmed prompts: %+v", previous.Members())
	}
	requireWire(t, old.Publish(team, previous.Generation()))
	check(nil, nil)

	confirmation.Started = func(string) bool { return false }
	starts[0].Turns = []string{}
	requireWire(t, statefile.SaveConfirmedPrompts(team, gen, starts[:1], confirmation))
	check([]string{}, nil)
}

func TestReceiptTurnDestinationsAreDetachedFromTheLaunch(t *testing.T) {
	edges := []string{"builder", "human"}
	launch := staffing.Restore(staffing.Registration{})
	launch.Receive([]staffing.Receipt{{Name: "demo-lead", TurnDestinations: edges}}, staffing.ReceivedInNewPane)
	edges[0] = "unexpected"
	saved := launch.ReceivedPrompts()
	saved[0].TurnDestinations[1] = "unexpected"
	snapshot := launch.Registration()
	snapshot.Received[0].TurnDestinations[0] = "unexpected"
	got := launch.ReceivedPrompts()[0].TurnDestinations
	if !slices.Equal(got, []string{"builder", "human"}) {
		t.Fatalf("receipt shared mutable destinations: %v", got)
	}
}
