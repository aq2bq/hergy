package turns

import (
	"encoding/json"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	v017 "github.com/aq2bq/hergy/internal/ops/internal/turns/internal/v017"
)

// The frozen writer is the oracle. In each iteration either writer may
// resume the last file. No model, test double, or new format defines legacy
// behaviour.
func TestMixedTurnWritersKeepLegacyKeys(t *testing.T) {
	name, err := domainname.ParseTeamName("demo")
	if err != nil {
		t.Fatal(err)
	}
	for seed := int64(1); seed <= 40; seed++ {
		random := rand.New(rand.NewSource(seed))
		dir := t.TempDir()
		baseline, mixed := filepath.Join(dir, "baseline.json"), filepath.Join(dir, "mixed.json")
		at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
		status := "idle"
		for step := 0; step < 72; step++ {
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
			current := Input{At: at, HookOnly: true, Before: []Agent{{Name: "dev", Status: before}},
				Now: []Agent{{Name: "dev", Status: status, Seq: step}}}
			switch kind {
			case 0:
				old.Tells = []v017.Tell{{From: "lead", To: "dev", At: at}}
				current.Tells = []Tell{{From: "lead", To: "dev", At: at}}
			case 3, 5:
				text := "the result"
				if kind == 5 {
					text = "human"
				}
				old.Signals = []v017.Signal{{Member: "dev", At: at, Text: text}}
				current.Signals = []Signal{{Member: "dev", At: at, Text: text}}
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
			if random.Intn(2) == 0 {
				writeOld(mixed)
			} else {
				state, err := Load(mixed, name.Observation())
				if err != nil {
					t.Fatal(err)
				}
				Step(state, current)
				if err := Save(mixed, state); err != nil {
					t.Fatal(err)
				}
			}
			want, got := readTurnKeys(t, baseline), readTurnKeys(t, mixed)
			if !reflect.DeepEqual(want, got) {
				t.Fatalf("seed=%d step=%d: old keys differ\nold %#v\nmixed %#v", seed, step, want, got)
			}
		}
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
