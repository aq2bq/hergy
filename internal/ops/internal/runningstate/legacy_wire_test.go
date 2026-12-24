package runningstate

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
)

func TestLegacyRegistrationGolden(t *testing.T) {
	launch := testLaunch(t)
	store, name, gen, at := legacyRegistration(t, launch)
	window, err := rexid.ParseWindow("window:01a27827-3a33-7c5c-b1d2-efc82d98023c")
	requireWire(t, err)
	block, err := rexid.ParseBlock("block:01a27827-3a33-7c5c-b1d2-efc82d98023c")
	requireWire(t, err)
	attempt, err := store.NewRexAttempt(name, gen, "demo-lead", agentkind.FromProfile("codex"))
	requireWire(t, err)
	requireWire(t, store.PlaceRexAttempt(name, gen, attempt, window, block))
	_, err = store.ObserveRexTurn(name, gen.String(), "demo-lead", attempt.ID, "codex", block, "conversation")
	requireWire(t, err)
	requireWire(t, store.Receive(name, gen, []Receipt{{Name: "demo-lead", Short: "lead",
		Prompt: "prompt", Command: "up", Time: at, Docs: []Doc{{Path: "role.md", Layer: "local", Text: "role"}},
		Start: "start", Env: "env", Executable: "/bin/hergy", Lang: "en"}}))
	requireWire(t, store.Hire(name, gen, legacyWorker(at)))

	got := readLegacyKeys(t, store, name)
	expected, err := os.ReadFile(filepath.Join("testdata", "registration.json"))
	requireWire(t, err)
	var want map[string]any
	requireWire(t, json.Unmarshal(expected, &want))
	want["project"] = launch.Project.String()
	want["team_yaml"] = launch.TeamYAML.String()
	args := want["rex_attempts"].(map[string]any)["demo-lead"].(map[string]any)
	args["id"] = attempt.ID
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("legacy registration changed:\ngot  %+v\nwant %+v", got, want)
	}
}

func TestLegacyRegistrationInterleaving(t *testing.T) {
	for seed := int64(1); seed <= 4; seed++ {
		launch := testLaunch(t)
		mainStore, mainName, mainGen, at := legacyRegistration(t, launch)
		mixedStore, mixedName, mixedGen, _ := legacyRegistration(t, launch)
		requireWire(t, mainStore.Receive(mainName, mainGen, legacyReceipt(at, "initial")))
		requireWire(t, mixedStore.Receive(mixedName, mixedGen, legacyReceipt(at, "initial")))
		random := rand.New(rand.NewSource(seed))
		for i := range 45 {
			step := random.Intn(7)
			when := at.Add(time.Duration(i+1) * time.Nanosecond)
			id := fmt.Sprintf("invocation-%d", i)
			mainStore.newInvocation = func() string { return id }
			mixedStore.newInvocation = func() string { return id }
			requireWire(t, applyWireStep(mainStore, mainName, mainGen, step, when))
			if random.Intn(2) == 0 {
				requireWire(t, applyLegacyWireStep(mixedStore, mixedName, step, when))
			} else {
				requireWire(t, applyWireStep(mixedStore, mixedName, mixedGen, step, when))
			}
			got, want := readLegacyKeys(t, mixedStore, mixedName), readLegacyKeys(t, mainStore, mainName)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("seed %d step %d (%d):\ngot  %+v\nwant %+v", seed, i, step, got, want)
			}
		}
	}
}

func legacyRegistration(t *testing.T, launch Launch) (Store, domainname.TeamName, Generation, time.Time) {
	t.Helper()
	store := At(t.TempDir())
	store.newGeneration = func() string { return "generation" }
	name := testName(t, "demo")
	gen, err := store.Begin(name, launch)
	requireWire(t, err)
	return store, name, gen, launch.StartedAt
}

func requireWire(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func legacyWorker(at time.Time) Worker {
	return Worker{Name: "demo-helper", From: "lead", Purpose: "research", Tab: "worker:demo/helper", Time: at}
}

func legacyReceipt(at time.Time, body string) []Receipt {
	return []Receipt{{Name: "demo-lead", Short: "lead", Prompt: body, Time: at, Start: "start", Env: "env"}}
}

func applyWireStep(store Store, name domainname.TeamName, gen Generation, step int, at time.Time) error {
	switch step {
	case 0:
		return store.Hire(name, gen, legacyWorker(at))
	case 1:
		return store.RemoveWorker(name, gen, "demo-helper")
	case 2:
		return store.Restart(name, gen, legacyReceipt(at, "refresh"))
	case 3:
		return store.Resend(name, gen, legacyReceipt(at, "reprompt"))
	}
	state, _, err := store.Read(name)
	if err != nil {
		return err
	}
	attempt, exists := state.RexAttempt("demo-lead")
	if step == 4 {
		kind := agentkind.FromProfile("codex")
		if exists && attempt.BlockID != "" {
			next, err := store.ReplaceRexAttempt(name, gen, attempt, kind)
			if err != nil {
				return err
			}
			return store.CancelRexAttempt(name, gen, next, attempt)
		}
		if exists {
			if err := store.CancelRexAttempt(name, gen, attempt, RexAttempt{}); err != nil {
				return err
			}
		}
		_, err := store.NewRexAttempt(name, gen, "demo-lead", kind)
		return err
	}
	if !exists {
		return nil
	}
	block, err := rexid.ParseBlock(legacyBlock)
	if err != nil {
		return err
	}
	if step == 5 {
		window, err := rexid.ParseWindow(legacyWindow)
		if err != nil {
			return err
		}
		return store.PlaceRexAttempt(name, gen, attempt, window, block)
	}
	_, err = store.ObserveRexTurn(name, gen.String(), attempt.Label, attempt.ID, "codex", block, "session")
	return err
}

// This writer retains only the fields the released writer knows, just as
// unmarshalling into its snapshot drops any fields introduced later.
const (
	legacyBlock  = "block:01a27827-3a33-7c5c-b1d2-efc82d98023c"
	legacyWindow = "window:01a27827-3a33-7c5c-b1d2-efc82d98023c"
)

func applyLegacyWireStep(store Store, name domainname.TeamName, step int, at time.Time) error {
	raw, err := os.ReadFile(store.Path(name))
	if err != nil {
		return err
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		return err
	}
	old := make(map[string]json.RawMessage, len(legacyKeys))
	for _, key := range legacyKeys {
		if value, ok := keys[key]; ok {
			old[key] = value
		}
	}
	switch step {
	case 0:
		old["workers"], err = json.Marshal([]Worker{legacyWorker(at)})
	case 1:
		var workers []Worker
		if err := json.Unmarshal(old["workers"], &workers); err != nil {
			return err
		}
		if len(workers) != 0 {
			workers = workers[:0]
		}
		old["workers"], err = json.Marshal(workers)
	case 2, 3:
		var prev []Receipt
		if err := json.Unmarshal(old["members"], &prev); err != nil {
			return err
		}
		next := legacyReceipt(at, "refresh")
		next[0].Env = prev[0].Env
		if step == 3 {
			next[0].Prompt, next[0].Start = "reprompt", prev[0].Start
		}
		old["members"], err = json.Marshal(next)
	case 4, 5, 6:
		var attempts map[string]RexAttempt
		if raw := old["rex_attempts"]; raw != nil {
			if err := json.Unmarshal(raw, &attempts); err != nil {
				return err
			}
		}
		const label = "demo-lead"
		attempt := attempts[label]
		if step == 4 && attempt.BlockID == "" {
			if attempts == nil {
				attempts = make(map[string]RexAttempt)
			}
			attempts[label] = RexAttempt{ID: store.newInvocation(), Label: label, Kind: agentkind.FromProfile("codex")}
		} else if step == 5 && attempt.ID != "" {
			attempt.WindowID, attempt.BlockID = legacyWindow, legacyBlock
			attempts[label] = attempt
		} else if step == 6 && attempt.ID != "" {
			attempt.SeenBlockID, attempt.SessionID = legacyBlock, "session"
			attempts[label] = attempt
		}
		if len(attempts) != 0 {
			old["rex_attempts"], err = json.Marshal(attempts)
		}
	}
	if err != nil {
		return err
	}
	data, err := json.Marshal(old)
	if err != nil {
		return err
	}
	return os.WriteFile(store.Path(name), data, 0o600)
}

var legacyKeys = []string{
	"rex_attempts", "reserved", "backend", "topology", "generation", "team", "definition", "project",
	"layer", "team_yaml", "workspace", "started_at", "executable", "lang", "members", "worker_definitions", "workers",
}

func readLegacyKeys(t *testing.T, store Store, name domainname.TeamName) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(store.Path(name))
	requireWire(t, err)
	var keys map[string]any
	requireWire(t, json.Unmarshal(raw, &keys))
	legacy := make(map[string]any, len(legacyKeys))
	for _, key := range legacyKeys {
		if value, ok := keys[key]; ok {
			legacy[key] = value
		}
	}
	return legacy
}
