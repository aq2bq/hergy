package runningstate

import (
	"errors"
	"os"
	"testing"
)

func TestSaveTopologyRechecksSourceAndWorkersButKeepsNewReceipts(t *testing.T) {
	store, launch, name := At(t.TempDir()), testLaunch(t), testName(t, "alpha")
	store.newGeneration = func() string { return "one" }
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(launch.TeamYAML.String(), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("original")
	generation, err := store.Begin(name, launch)
	if err != nil {
		t.Fatal(err)
	}
	open := requireState(t, store, name)
	hash := open.TopologyHash("original")
	write("other")
	if _, err := store.SaveTopology(open, hash, "mine"); !errors.Is(err, ErrTopologyChanged) {
		t.Fatalf("changed source: %v", err)
	}
	write("original")
	if err := store.Hire(name, generation, Worker{Name: "alpha-extra"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveTopology(open, hash, "mine"); !errors.Is(err, ErrTopologyChanged) {
		t.Fatalf("concurrent hire: %v", err)
	}
	current := requireState(t, store, name)
	if err := store.Receive(name, generation, []Receipt{{Name: "alpha-lead", Prompt: "received", Time: launch.StartedAt}}); err != nil {
		t.Fatal(err)
	}
	saved, err := store.SaveTopology(current, hash, "mine")
	if err != nil {
		t.Fatal(err)
	}
	if saved.Topology() != (Topology{Base: "original", Edited: "mine"}) || len(saved.Workers()) != 1 || len(saved.Members()) != 1 || saved.Members()[0].Prompt != "received" {
		t.Fatalf("lost state: %+v", saved)
	}
	if _, err := store.SaveTopology(current, hash, "another"); !errors.Is(err, ErrTopologyChanged) {
		t.Fatalf("second writer: %v", err)
	}
}
