package statefile

import (
	"encoding/json"
	"os"
	"testing"
)

func TestRexWorkspaceRequiresCompleteSession(t *testing.T) {
	store, teamInstance := At(t.TempDir()), testName(t, "demo")
	launch := testLaunch(t)
	if _, err := store.Begin(teamInstance, launch); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(store.Path(teamInstance))
	if err != nil {
		t.Fatal(err)
	}
	var data LegacyRegistration
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	data.Workspace.ID = "block:01a27827-3a33-7c5c-b1d2-efc82d98023c"
	if err := store.write(teamInstance, data); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Read(teamInstance); err == nil {
		t.Fatal("read accepted a block as a Rex session")
	}
	launch.Workspace = data.Workspace
	if _, err := store.Begin(teamInstance, launch); err == nil {
		t.Fatal("new run accepted a block as a Rex session")
	}
}
