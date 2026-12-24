package runningstate

import (
	cryptorand "crypto/rand"
	"encoding/json"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	v017 "github.com/aq2bq/hergy/internal/ops/internal/runningstate/internal/v017"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
	"github.com/aq2bq/hergy/internal/staffing/statefile"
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

	got := readLegacyKeys(t, store.Path(name))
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

const legacyTopology = "members: [lead]\n"

func TestLegacyRegistrationInterleaving(t *testing.T) {
	for seed := int64(1); seed <= 4; seed++ {
		input := testLaunch(t)
		requireWire(t, os.WriteFile(input.TeamYAML.String(), []byte(legacyTopology), 0o600))
		mainName := testName(t, "demo")
		mainStore := v017.At(t.TempDir())
		mixedDir := t.TempDir()
		mixedStore, mixedOld := At(mixedDir), v017.At(mixedDir)
		previousLaunch := v017.Launch{
			Definition: input.Definition, Project: input.Project, Layer: input.Layer, TeamYAML: input.TeamYAML,
			Workspace: v017.Workspace(input.Workspace), StartedAt: input.StartedAt, Executable: input.Executable, Lang: input.Lang,
		}
		for _, slot := range input.Workers {
			previousLaunch.Workers = append(previousLaunch.Workers, v017.WorkerDefinition(slot))
		}
		mainGen, err := mainStore.Reserve(mainName, previousLaunch, v017.Generation{})
		requireWire(t, err)
		_, err = mainStore.NewRexAttempt(mainName, mainGen, "demo-lead", agentkind.FromProfile("codex"))
		requireWire(t, err)
		requireWire(t, mainStore.Receive(mainName, mainGen, oldReceipts(input.StartedAt, "initial")))
		raw, err := os.ReadFile(mainStore.Path(mainName))
		requireWire(t, err)
		requireWire(t, os.WriteFile(mixedStore.Path(mainName), raw, 0o600))
		mixedGen := requireState(t, mixedStore, mainName).Generation()

		random := rand.New(rand.NewSource(seed))
		for i := range 45 {
			step := random.Intn(9)
			when := input.StartedAt.Add(time.Duration(i+1) * time.Nanosecond)
			requireWire(t, applyLegacyWireStep(mainStore, mainName, mainGen, step, when))
			if random.Intn(2) == 0 {
				requireWire(t, applyLegacyWireStep(mixedOld, mainName, mainGen, step, when))
			} else {
				requireWire(t, applyWireStep(mixedStore, mainName, mixedGen, step, when))
			}
			got := readLegacyKeys(t, mixedStore.Path(mainName))
			want := readLegacyKeys(t, mainStore.Path(mainName))
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("seed %d step %d (%d):\ngot  %+v\nwant %+v", seed, i, step, got, want)
			}
		}
	}
}

func legacyRegistration(t *testing.T, launch Launch) (Store, domainname.TeamName, Generation, time.Time) {
	t.Helper()
	store := Store{statefile.AtWithIDs(t.TempDir(), func() string { return "generation" }, cryptorand.Text)}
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
	switch step {
	case 7:
		return store.Publish(name, gen)
	case 8:
		_, err := store.SaveTopology(state, state.TopologyHash(legacyTopology), at.Format(time.RFC3339Nano))
		return err
	}
	if step == 4 {
		if !exists || attempt.BlockID == "" {
			return nil
		}
		next, err := store.ReplaceRexAttempt(name, gen, attempt, agentkind.FromProfile("codex"))
		if err != nil {
			return err
		}
		return store.CancelRexAttempt(name, gen, next, attempt)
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

const (
	legacyBlock  = "block:01a27827-3a33-7c5c-b1d2-efc82d98023c"
	legacyWindow = "window:01a27827-3a33-7c5c-b1d2-efc82d98023c"
)

func oldReceipts(at time.Time, body string) []v017.Receipt {
	r := legacyReceipt(at, body)[0]
	return []v017.Receipt{{Name: r.Name, Short: r.Short, Prompt: r.Prompt, Time: r.Time, Start: r.Start, Env: r.Env}}
}

func applyLegacyWireStep(store v017.Store, name domainname.TeamName, gen v017.Generation, step int, at time.Time) error {
	switch step {
	case 0:
		return store.Hire(name, gen, v017.Worker(legacyWorker(at)))
	case 1:
		return store.RemoveWorker(name, gen, "demo-helper")
	case 2:
		return store.Restart(name, gen, oldReceipts(at, "refresh"))
	case 3:
		return store.Resend(name, gen, oldReceipts(at, "reprompt"))
	}
	state, _, err := store.Read(name)
	if err != nil {
		return err
	}
	attempt, exists := state.RexAttempt("demo-lead")
	switch step {
	case 7:
		return store.Publish(name, gen)
	case 8:
		_, err := store.SaveTopology(state, state.TopologyHash(legacyTopology), at.Format(time.RFC3339Nano))
		return err
	}
	if !exists {
		return nil
	}
	if step == 4 {
		if attempt.BlockID == "" {
			return nil
		}
		next, err := store.ReplaceRexAttempt(name, gen, attempt, agentkind.FromProfile("codex"))
		if err != nil {
			return err
		}
		return store.CancelRexAttempt(name, gen, next, attempt)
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

var legacyKeys = []string{
	"rex_attempts", "reserved", "backend", "topology", "generation", "team", "definition", "project",
	"layer", "team_yaml", "workspace", "started_at", "executable", "lang", "members", "worker_definitions", "workers",
}

func readLegacyKeys(t *testing.T, path string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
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

func TestLegacyWriterCanDropFactsDuringReplacement(t *testing.T) {
	input := testLaunch(t)
	name := testName(t, "demo")
	against := v017.At(t.TempDir())
	gen, err := against.Begin(name, v017.Launch{
		Definition: input.Definition, Project: input.Project, Layer: input.Layer, TeamYAML: input.TeamYAML,
		Workspace: v017.Workspace(input.Workspace), StartedAt: input.StartedAt,
	})
	requireWire(t, err)
	window, err := rexid.ParseWindow(legacyWindow)
	requireWire(t, err)
	oldBlock, err := rexid.ParseBlock(legacyBlock)
	requireWire(t, err)
	newBlock, err := rexid.ParseBlock("block:01a27827-3a33-7c5c-b1d2-efc82d98023d")
	requireWire(t, err)
	kind := agentkind.FromProfile("codex")
	old, err := against.NewRexAttempt(name, gen, "demo-lead", kind)
	requireWire(t, err)
	requireWire(t, against.PlaceRexAttempt(name, gen, old, window, oldBlock))
	old.BlockID, old.WindowID = oldBlock.String(), window.String()

	dir := t.TempDir()
	mixed, oldWriter := At(dir), v017.At(dir)
	base, err := os.ReadFile(against.Path(name))
	requireWire(t, err)
	requireWire(t, os.WriteFile(mixed.Path(name), base, 0o600))
	mixedGen := requireState(t, mixed, name).Generation()
	next, err := against.ReplaceRexAttempt(name, gen, old, kind)
	requireWire(t, err)
	mixed = Store{statefile.AtWithIDs(dir, cryptorand.Text, func() string { return next.ID })}
	mixedNext, err := mixed.ReplaceRexAttempt(name, mixedGen, RexAttempt(old), kind)
	requireWire(t, err)
	requireWire(t, against.PlaceRexAttempt(name, gen, next, window, newBlock))
	requireWire(t, mixed.PlaceRexAttempt(name, mixedGen, mixedNext, window, newBlock))
	if len(requireState(t, mixed, name).Staffing().Registration().Replacements) != 1 {
		t.Fatal("new writer did not retain the exchange during placement")
	}
	_, err = against.ObserveRexTurn(name, gen.String(), next.Label, next.ID, "codex", newBlock, "conversation")
	requireWire(t, err)
	_, err = oldWriter.ObserveRexTurn(name, gen.String(), next.Label, next.ID, "codex", newBlock, "conversation")
	requireWire(t, err)
	if len(requireState(t, mixed, name).Staffing().Registration().Replacements) != 0 {
		t.Fatal("old write should discard the optional exchange facts")
	}
	next.BlockID, next.WindowID = newBlock.String(), window.String()
	mixedNext.BlockID, mixedNext.WindowID = next.BlockID, next.WindowID
	requireWire(t, against.RestoreRexAttempt(name, gen, next, old))
	requireWire(t, mixed.RestoreRexAttempt(name, mixedGen, mixedNext, RexAttempt(old)))
	if got, want := readLegacyKeys(t, mixed.Path(name)), readLegacyKeys(t, against.Path(name)); !reflect.DeepEqual(got, want) {
		t.Fatalf("mixed-writer rollback: got %+v, want %+v", got, want)
	}
}

func TestLegacyWriterCanReadAndRetireAStaffingRegistration(t *testing.T) {
	launch := testLaunch(t)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	legacy, err := v017.Open()
	requireWire(t, err)
	newStore, err := Open()
	requireWire(t, err)
	name := testName(t, "demo")

	for _, method := range []string{"end", "end generation", "finish"} {
		t.Run(method, func(t *testing.T) {
			gen, err := newStore.Reserve(name, launch, Generation{})
			requireWire(t, err)
			requireWire(t, newStore.Publish(name, gen))
			_, err = newStore.NewRexAttempt(name, gen, "demo-lead", agentkind.FromProfile("codex"))
			requireWire(t, err)
			requireWire(t, newStore.Receive(name, gen, legacyReceipt(launch.StartedAt, "prompt")))
			requireWire(t, newStore.Hire(name, gen, legacyWorker(launch.StartedAt)))

			runs, err := legacy.List()
			requireWire(t, err)
			if len(runs) != 1 {
				t.Fatalf("legacy listed %d runs", len(runs))
			}
			old := runs[0]
			if old.Name() != name || old.Launch().TeamYAML != launch.TeamYAML ||
				len(old.Members()) != 1 || old.Members()[0].Prompt != "prompt" ||
				len(old.Workers()) != 1 || old.Workers()[0].Name != "demo-helper" ||
				len(old.RexAttempts()) != 1 || old.RexAttempts()[0].Label != "demo-lead" {
				t.Fatal("older reader did not see the projected registration")
			}
			current, _, err := legacy.Read(name)
			requireWire(t, err)
			if !old.SameReading(current) || !legacy.SameFile(old) {
				t.Fatal("legacy reader lost the registered file identity")
			}
			requireWire(t, legacy.IfUnregistered(name, func() error {
				t.Fatal("legacy cleanup ran while the launch was registered")
				return nil
			}))
			switch method {
			case "end":
				requireWire(t, legacy.End(name))
			case "end generation":
				requireWire(t, legacy.EndGeneration(name, old.Generation()))
			case "finish":
				cleaned := false
				requireWire(t, legacy.Finish(name, old.Generation(), func() error { cleaned = true; return nil }))
				if !cleaned {
					t.Fatal("legacy finish skipped cleanup")
				}
			}
			_, exists, err := newStore.Read(name)
			requireWire(t, err)
			if exists || legacy.SameFile(old) {
				t.Fatal("registration survived the legacy down")
			}
		})
	}
}

func testLaunch(t *testing.T) Launch {
	t.Helper()
	def, _ := domainname.ParseDefinitionName("definition")
	root, err := domainplace.NewProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path, err := domainplace.NewProject(filepath.Join(root.String(), "team.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return Launch{Definition: def, Project: root, Layer: "local", TeamYAML: path, Workspace: Workspace{ID: "session:01a27827-3a32-7de2-8311-7bab3356b0bd", Label: "work"},
		StartedAt: time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC), Executable: "/bin/hergy", Lang: "en",
		Workers: []WorkerDefinition{{From: "lead", Purpose: "research", Profile: "engine", Start: "start", Env: "env"}}}
}

func testName(t *testing.T, raw string) domainname.TeamName {
	t.Helper()
	name, err := domainname.ParseTeamName(raw)
	if err != nil {
		t.Fatal(err)
	}
	return name
}

func requireState(t *testing.T, store Store, name domainname.TeamName) State {
	t.Helper()
	state, exists, err := store.Read(name)
	if err != nil || !exists {
		t.Fatalf("Read(%s): exists=%t err=%v", name, exists, err)
	}
	return state
}
