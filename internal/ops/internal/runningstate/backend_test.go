package runningstate

import (
	"encoding/json"
	"os"
	"testing"
)

func TestBackendBelongsToLaunch(t *testing.T) {
	store, name := At(t.TempDir()), testName(t, "demo")
	launch := testLaunch(t)
	launch.Workspace.ID = "session:01a27827-3a32-7de2-8311-7bab3356b0bd"
	for _, b := range []Backend{Rex(), Herdr()} {
		launch.Backend = b
		gen, err := store.Begin(name, launch)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Hire(name, gen, Worker{Name: "demo-extra"}); err != nil {
			t.Fatal(err)
		}
		if got := requireState(t, store, name).Launch().Backend; got != b {
			t.Fatalf("read backend %+v, want %+v", got, b)
		}
	}
	raw, err := os.ReadFile(store.Path(name))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["backend"]) != `"herdr"` {
		t.Fatalf("new record omitted backend: %s", raw)
	}
	delete(fields, "backend")
	for _, value := range []string{"", `"other"`, `""`, "null"} {
		if value != "" {
			fields["backend"] = json.RawMessage(value)
		}
		data, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(store.Path(name), data, 0600); err != nil {
			t.Fatal(err)
		}
		if value == "" {
			if requireState(t, store, name).Launch().Backend != Herdr() {
				t.Fatal("legacy launch must stay on herdr")
			}
		} else if _, _, err := store.Read(name); err == nil {
			t.Fatalf("accepted backend %s", value)
		}
	}
}

func TestRexWorkspaceRequiresCompleteSession(t *testing.T) {
	store, team := At(t.TempDir()), testName(t, "demo")
	launch := testLaunch(t)
	launch.Workspace.ID = "block:01a27827-3a33-7c5c-b1d2-efc82d98023c"
	if _, err := store.Begin(team, launch); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(store.Path(team))
	if err != nil {
		t.Fatal(err)
	}
	var data snapshot
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	data.Backend = Rex()
	if err := store.write(team, data); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Read(team); err == nil {
		t.Fatal("read accepted a block as a Rex session")
	}
	launch.Backend = Rex()
	if _, err := store.Begin(team, launch); err == nil {
		t.Fatal("new run accepted a block as a Rex session")
	}
}
