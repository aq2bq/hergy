package statefile_test

import (
	cryptorand "crypto/rand"
	"encoding/json"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	staffing "github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	v017 "github.com/aq2bq/hergy/internal/staffing/statefile/internal/v017"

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
	agent, ok := requireState(t, store, name).Staffing().Agent("demo-lead")
	if !ok {
		t.Fatal("the placed member is missing")
	}
	requireWire(t, store.RecordPromptResult(name, staffing.PromptInput{
		Agent: agent.Ref, Operation: staffing.PromptInitial, Short: "lead", Body: "prompt", Command: "up",
		Docs:  []staffing.RuleText{{Path: "role.md", Layer: "local", Text: "role"}},
		Start: "start", Env: "env", Executable: "/bin/hergy", Lang: "en",
	}, staffing.ReceiptConfirmed, at))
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
		mainName := testName(t)
		mainStore := v017.At(t.TempDir())
		mixedDir := t.TempDir()
		mixedStore, mixedOld := statefile.At(mixedDir), v017.At(mixedDir)
		previousLaunch := v017.Launch{
			Definition: input.Template, Project: input.Project, Layer: input.Layer, TeamYAML: input.TeamYAML,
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
			if random.Intn(2) == 0 || step == 2 {
				requireWire(t, applyLegacyWireStep(mixedOld, mainName, mainGen, step, when))
			} else {
				requireWire(t, applyWireStep(mixedStore, mainName, mixedGen, step, when))
			}
			if step == 2 {
				if got := requireState(t, mixedStore, mainName).Members(); len(got) != 1 || got[0].Prompt != "refresh" {
					t.Fatalf("legacy restart receipt was lost: %+v", got)
				}
			}
			got := readLegacyKeys(t, mixedStore.Path(mainName))
			want := readLegacyKeys(t, mainStore.Path(mainName))
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("seed %d step %d (%d):\ngot  %+v\nwant %+v", seed, i, step, got, want)
			}
		}
	}
}

func legacyRegistration(t *testing.T, launch statefile.LaunchInputs) (statefile.Store, domainname.InstanceName, staffing.LaunchRef, time.Time) {
	t.Helper()
	store := statefile.AtWithIDs(t.TempDir(), func() string { return "generation" }, cryptorand.Text)
	name := testName(t)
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

func legacyWorker(at time.Time) statefile.Worker {
	return statefile.Worker{Name: "demo-helper", From: "lead", Purpose: "research", Tab: "worker:demo/helper", Time: at}
}

func legacyReceipt(at time.Time, body string) []statefile.Receipt {
	return []statefile.Receipt{{Name: "demo-lead", Short: "lead", Prompt: body, Time: at, Start: "start", Env: "env"}}
}

func applyWireStep(store statefile.Store, name domainname.InstanceName, gen staffing.LaunchRef, step int, at time.Time) error {
	switch step {
	case 0:
		return store.Hire(name, gen, legacyWorker(at))
	case 1:
		return store.RemoveWorker(name, gen, "demo-helper")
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
		next, err := store.ReplaceRexAttempt(name, gen, attempt, "", agentkind.FromProfile("codex"))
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

func applyLegacyWireStep(store v017.Store, name domainname.InstanceName, gen v017.Generation, step int, at time.Time) error {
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
	name := testName(t)
	against := v017.At(t.TempDir())
	gen, err := against.Begin(name, v017.Launch{
		Definition: input.Template, Project: input.Project, Layer: input.Layer, TeamYAML: input.TeamYAML,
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
	mixed, oldWriter := statefile.At(dir), v017.At(dir)
	base, err := os.ReadFile(against.Path(name))
	requireWire(t, err)
	requireWire(t, os.WriteFile(mixed.Path(name), base, 0o600))
	mixedState := requireState(t, mixed, name)
	mixedGen := mixedState.Generation()
	mixedOld, ok := mixedState.RexAttempt(old.Label)
	if !ok {
		t.Fatal("mixed writer did not read the original attempt")
	}
	next, err := against.ReplaceRexAttempt(name, gen, old, kind)
	requireWire(t, err)
	mixed = statefile.AtWithIDs(dir, cryptorand.Text, func() string { return next.ID })
	mixedNext, err := mixed.ReplaceRexAttempt(name, mixedGen, mixedOld, "", kind)
	requireWire(t, err)
	requireWire(t, against.PlaceRexAttempt(name, gen, next, window, newBlock))
	requireWire(t, mixed.PlaceRexAttempt(name, mixedGen, mixedNext, window, newBlock))
	if len(requireState(t, mixed, name).Staffing().Registration().Replacements) != 1 {
		t.Fatal("new writer did not retain the exchange during placement")
	}
	mixedNext.BlockID, mixedNext.WindowID = newBlock.String(), window.String()
	_, err = mixed.ReplacementClosed(name, mixedGen, mixedNext, staffing.CloseRefused)
	requireWire(t, err)
	pending := requireState(t, mixed, name).Staffing().PendingCleanups()
	if len(pending) != 1 || pending[0].Previous.Pane != staffing.PaneRef(oldBlock.String()) {
		t.Fatalf("reopened pending cleanup = %+v", pending)
	}
	_, err = against.ObserveRexTurn(name, gen.String(), next.Label, next.ID, "codex", newBlock, "conversation")
	requireWire(t, err)
	_, err = oldWriter.ObserveRexTurn(name, gen.String(), next.Label, next.ID, "codex", newBlock, "conversation")
	requireWire(t, err)
	if len(requireState(t, mixed, name).Staffing().Registration().Replacements) != 0 {
		t.Fatal("old write should discard the optional exchange facts")
	}
	closed, err := mixed.CompletePendingCleanup(name, pending[0], func() (staffing.PaneCloseResult, error) {
		t.Fatal("cleanup attempted to close a pane after an older writer dropped its ownership")
		return staffing.PaneStillVisible, nil
	})
	requireWire(t, err)
	if closed {
		t.Fatal("cleanup settled an exchange that the older writer dropped")
	}
	next.BlockID, next.WindowID = newBlock.String(), window.String()
	mixedNext.BlockID, mixedNext.WindowID = next.BlockID, next.WindowID
	requireWire(t, against.RestoreRexAttempt(name, gen, next, old))
	_, err = mixed.RollBackReplacement(name, mixedGen, mixedNext, mixedOld, staffing.CloseRefused, staffing.Closed)
	requireWire(t, err)
	if got, want := readLegacyKeys(t, mixed.Path(name)), readLegacyKeys(t, against.Path(name)); !reflect.DeepEqual(got, want) {
		t.Fatalf("mixed-writer rollback: got %+v, want %+v", got, want)
	}
}

func TestLegacyWriterCanReadAndRetireAStaffingRegistration(t *testing.T) {
	launch := testLaunch(t)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	legacy, err := v017.Open()
	requireWire(t, err)
	newStore, err := statefile.Open()
	requireWire(t, err)
	name := testName(t)

	for _, method := range []string{"end", "end generation", "finish"} {
		t.Run(method, func(t *testing.T) {
			gen, err := newStore.Reserve(name, launch, "", staffing.LaunchDown{})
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

func testLaunch(t *testing.T) statefile.LaunchInputs {
	t.Helper()
	def, _ := domainname.ParseTemplateName("definition")
	root, err := domainplace.NewProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path, err := domainplace.NewProject(filepath.Join(root.String(), "team.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return statefile.LaunchInputs{Template: def, Project: root, Layer: "local", TeamYAML: path, Workspace: statefile.Workspace{ID: "session:01a27827-3a32-7de2-8311-7bab3356b0bd", Label: "work"},
		StartedAt: time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC), Executable: "/bin/hergy", Lang: "en",
		Workers: []statefile.WorkerTemplate{{From: "lead", Purpose: "research", Profile: "engine", Start: "start", Env: "env"}}}
}

func testName(t *testing.T) domainname.InstanceName {
	t.Helper()
	name, err := domainname.ParseInstanceName("demo")
	if err != nil {
		t.Fatal(err)
	}
	return name
}

func requireState(t *testing.T, store statefile.Store, name domainname.InstanceName) statefile.Reading {
	t.Helper()
	state, exists, err := store.Read(name)
	if err != nil || !exists {
		t.Fatalf("Read(%s): exists=%t err=%v", name, exists, err)
	}
	return state
}

func TestLegacyWatcherPlacementSurvivesANewWriter(t *testing.T) {
	input := testLaunch(t)
	dir := t.TempDir()
	old, current := v017.At(dir), statefile.At(dir)
	teamInstance := testName(t)
	gen, err := old.Reserve(teamInstance, v017.Launch{
		Definition: input.Template, Project: input.Project, Layer: input.Layer, TeamYAML: input.TeamYAML,
		Workspace: v017.Workspace(input.Workspace), StartedAt: input.StartedAt, Executable: input.Executable, Lang: input.Lang,
	}, v017.Generation{})
	requireWire(t, err)
	window, err := rexid.ParseWindow("window:01a27827-3a33-7c5c-b1d2-efc82d98023c")
	requireWire(t, err)
	block, err := rexid.ParseBlock("block:01a27827-3a33-7c5c-b1d2-efc82d98023c")
	requireWire(t, err)
	label := teamInstance.Observation().Watcher().String()
	watcher, err := old.NewRexAttempt(teamInstance, gen, label, agentkind.Kind{})
	requireWire(t, err)
	requireWire(t, old.PlaceRexAttempt(teamInstance, gen, watcher, window, block))
	before := readLegacyKeys(t, current.Path(teamInstance))["rex_attempts"]

	state, exists, err := current.Read(teamInstance)
	requireWire(t, err)
	if !exists {
		t.Fatal("old writer's registration was not read")
	}
	placed, ok := state.RexAttempt(label)
	if !ok || placed.ID != watcher.ID || placed.BlockID != block.String() || placed.WindowID != window.String() {
		t.Fatalf("watcher placement = %+v", placed)
	}
	model := state.Staffing()
	savedWatcher, ok := model.Watcher()
	if !ok || savedWatcher.Ref != staffing.WatcherRef(watcher.ID) || savedWatcher.Pane != staffing.PaneRef(block.String()) {
		t.Fatalf("legacy watcher was not restored separately: %+v", savedWatcher)
	}
	if _, ok := model.Invocation(label); ok {
		t.Fatal("legacy watcher was restored as an invocation")
	}
	if panes := model.PlanDown().Panes(); len(panes) != 1 || panes[0] != staffing.PaneRef(block.String()) {
		t.Fatalf("down with only the watcher = %v", panes)
	}

	requireWire(t, current.Receive(teamInstance, state.Generation(), []statefile.Receipt{{Name: "demo-lead", Prompt: "prompt"}}))
	after := readLegacyKeys(t, current.Path(teamInstance))["rex_attempts"]
	if !reflect.DeepEqual(after, before) {
		t.Fatalf("watcher wire value changed: %+v -> %+v", before, after)
	}
	saved, exists, err := old.Read(teamInstance)
	requireWire(t, err)
	placedByOld, ok := saved.RexAttempt(label)
	if !exists || !ok || placedByOld.BlockID != block.String() {
		t.Fatalf("old writer could not read the saved watcher: %+v", placedByOld)
	}
}

func TestLegacyWriterCanDownAndUpDuringApplyAfterPaneLoss(t *testing.T) {
	input := testLaunch(t)
	current, teamInstance, gen, _ := legacyRegistration(t, input)
	old := v017.At(filepath.Dir(current.Path(teamInstance)))
	window, err := rexid.ParseWindow(legacyWindow)
	requireWire(t, err)
	block, err := rexid.ParseBlock(legacyBlock)
	requireWire(t, err)
	kind := agentkind.FromProfile("codex")
	label := "demo-lead"
	first, err := current.NewRexAttempt(teamInstance, gen, label, kind)
	requireWire(t, err)
	requireWire(t, current.PlaceRexAttempt(teamInstance, gen, first, window, block))
	before := requireState(t, current, teamInstance)
	agent, ok := before.Staffing().Agent(label)
	if !ok {
		t.Fatal("first invocation was not placed")
	}
	next, err := current.StageMemberAfterPaneLoss(teamInstance, agent.Ref, staffing.PaneClose{Pane: agent.Ref.Pane, Result: staffing.Closed}, kind)
	requireWire(t, err)
	staged := requireState(t, current, teamInstance)
	attempt, ok := staged.RexAttempt(label)
	if !ok || attempt.ID != next.ID || attempt.BlockID != "" {
		t.Fatalf("current reader did not see the pending request: %+v", attempt)
	}
	raw, err := os.ReadFile(current.Path(teamInstance))
	requireWire(t, err)
	var wire statefile.File
	requireWire(t, json.Unmarshal(raw, &wire))
	if wire.Staffing.Replacements[label].Stage != 3 {
		t.Fatalf("prepared apply did not use the existing closed stage: %+v", wire.Staffing.Replacements)
	}

	checkOld := func() v017.State {
		t.Helper()
		legacy, exists, err := old.Read(teamInstance)
		requireWire(t, err)
		placed, ok := legacy.RexAttempt(label)
		if !exists || !ok || placed.ID != first.ID || placed.BlockID != block.String() || placed.WindowID != window.String() {
			t.Fatalf("previous pane reference was not preserved for v0.17: %+v", placed)
		}
		return legacy
	}
	legacy := checkOld()
	requireWire(t, old.Publish(teamInstance, legacy.Generation()))
	legacy = checkOld()
	if err := current.PlaceRexAttempt(teamInstance, gen, next, window, block); err == nil {
		t.Fatal("a request was accepted after the older writer dropped its reservation")
	}
	var checked []string
	requireWire(t, old.Finish(teamInstance, legacy.Generation(), func() error {
		for _, pane := range legacy.RexAttempts() {
			checked = append(checked, pane.BlockID)
		}
		return nil
	}))
	if len(checked) != 1 || checked[0] != block.String() {
		t.Fatalf("v0.17 down checked panes %v", checked)
	}
	fresh, err := old.Reserve(teamInstance, v017.Launch{
		Definition: input.Template, Project: input.Project, Layer: input.Layer, TeamYAML: input.TeamYAML,
		Workspace: v017.Workspace(input.Workspace), StartedAt: input.StartedAt, Executable: input.Executable, Lang: input.Lang,
	}, v017.Generation{})
	requireWire(t, err)
	started, err := old.NewRexAttempt(teamInstance, fresh, label, kind)
	requireWire(t, err)
	requireWire(t, old.PlaceRexAttempt(teamInstance, fresh, started, window, block))
	requireWire(t, old.Publish(teamInstance, fresh))
	run := requireState(t, current, teamInstance)
	if got, ok := run.RexAttempt(label); !ok || got.ID != started.ID || run.Generation().String() != fresh.String() {
		t.Fatalf("v0.17 up did not start a fresh launch: %+v", got)
	}
}
