package statefile_test

import (
	"encoding/json"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
	"github.com/aq2bq/hergy/internal/turntaking/rexadapter"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
	v017 "github.com/aq2bq/hergy/internal/turntaking/statefile/internal/v017"
)

// The frozen writer is the oracle. In each iteration either writer may
// resume the last file. No model, test double, or new format defines legacy
// behaviour.
func TestMixedTurnWritersKeepLegacyKeys(t *testing.T) {
	name, err := domainname.ParseInstanceName("demo")
	if err != nil {
		t.Fatal(err)
	}
	launch := staffing.Restore(staffing.Registration{Ref: "generation", Instance: "demo", Invocations: map[string]staffing.Invocation{
		"dev": {Label: "dev", ID: "dev-1", Pane: "dev-pane"},
	}})
	dev, _ := launch.Agent("dev")
	lead := launch.Member("lead")
	roster := []staffing.Participation{{Label: "dev", Member: dev.Ref.Member, Agent: dev.Ref}, {Label: "lead", Member: lead, Agent: staffing.AgentRef{Member: lead}}}
	// Seed 1 balances the two writers; seed 2 favors the old writer.
	// Both switch in both directions.
	var legacyToModel, modelToLegacy bool
	for _, seed := range compatibilitySeeds(40, 1, 2) {
		random := rand.New(rand.NewSource(seed))
		dir := t.TempDir()
		baseline, mixed := filepath.Join(dir, "baseline.json"), filepath.Join(dir, "mixed.json")
		at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
		status := "idle"
		var previousModel bool
		for step := range 72 {
			before := status
			kind := step % 6
			switch kind {
			case 1, 4:
				status = "working"
			case 2, 5:
				status = "idle"
			}
			at = at.Add(time.Duration(1+random.Intn(3)) * time.Second)
			old := v017.Input{At: at, HookOnly: true, Before: []v017.Agent{{Name: "dev", Status: before}},
				Now: []v017.Agent{{Name: "dev", Status: status, Seq: step}}}
			switch kind {
			case 0:
				old.Tells = []v017.Tell{{From: "lead", To: "dev", At: at}}
			case 3, 5:
				text := "the result"
				if kind == 5 {
					text = "human"
				}
				old.Signals = []v017.Signal{{Member: "dev", At: at, Text: text}}
			}
			writeOld := func(path string) {
				t.Helper()
				state, err := v017.Load(path, name.Observation())
				if err != nil {
					t.Fatal(err)
				}
				v017.Step(state, old)
				if err := v017.Save(path, state); err != nil {
					t.Fatal(err)
				}
			}
			writeOld(baseline)
			writeModel := random.Intn(2) != 0
			legacyToModel = legacyToModel || step > 0 && !previousModel && writeModel
			modelToLegacy = modelToLegacy || step > 0 && previousModel && !writeModel
			previousModel = writeModel
			if !writeModel {
				writeOld(mixed)
			} else {
				teamInstance, legacy, err := turnfile.ReadInstance(mixed)
				if err != nil {
					t.Fatal(err)
				}
				if teamInstance == nil {
					if legacy == nil {
						legacy = &turnfile.LegacyState{Instance: "demo", Holder: "human"}
					}
					legacy.Roster = turnfile.LegacyRoster{Launch: launch.Ref(), Name: "demo", Members: roster, ReadAt: at}
					teamInstance, err = turnfile.ImportLegacy(*legacy)
					if err != nil {
						t.Fatal(err)
					}
				}
				reading := turntaking.PaneReadings{At: at,
					Before: []turntaking.PaneReading{rexadapter.ReadPane(dev.Ref, rexclient.ParseStatus(before), step-1, time.Time{}, false)},
					Now:    []turntaking.PaneReading{rexadapter.ReadPane(dev.Ref, rexclient.ParseStatus(status), step, time.Time{}, false)}}
				for _, note := range old.Tells {
					(turnfile.Tell{From: note.From, To: note.To, Body: note.Body, At: note.At}).Record(teamInstance, staffing.AcceptedTellOrigin{})
				}
				for _, note := range old.Signals {
					fact, result := launch.AcceptTurnDone(staffing.TurnDoneSignal{Launch: launch.Ref(), Label: "dev", ID: dev.Ref.ID, Pane: dev.Ref.Pane, At: note.At, Text: note.Text})
					if result != staffing.SignalAccepted {
						t.Fatal("valid fixture hook refused")
					}
					reading.Signals = append(reading.Signals, fact)
				}
				teamInstance.ReadPanes(reading)
				if err := turnfile.Write(mixed, "demo", teamInstance); err != nil {
					t.Fatal(err)
				}
			}
			want, got := readTurnKeys(t, baseline), readTurnKeys(t, mixed)
			if !reflect.DeepEqual(want, got) {
				t.Fatalf("seed=%d step=%d: old keys differ\nold %#v\nmixed %#v", seed, step, want, got)
			}
		}
	}
	if !legacyToModel || !modelToLegacy {
		t.Fatal("mixed writers did not switch in both directions")
	}
}

func readTurnKeys(t *testing.T, path string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]any
	if err := json.Unmarshal(raw, &keys); err != nil {
		t.Fatal(err)
	}
	delete(keys, "turntaking")
	return keys
}
