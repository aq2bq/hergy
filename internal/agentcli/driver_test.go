package agentcli

import "testing"

func TestIntegratedKindsFollowsDriverTable(t *testing.T) {
	kinds := KindChoices()
	if len(kinds) != len(drivers) {
		t.Fatalf("got %d choices for %d drivers", len(kinds), len(drivers))
	}
	for i, driver := range drivers {
		if kinds[i].Name != driver.name {
			t.Errorf("choice %d = %q, want %q", i, kinds[i].Name, driver.name)
		}
	}
}

func TestKindsHandsOutACopy(t *testing.T) {
	kinds := KindChoices()
	if len(kinds) == 0 {
		t.Fatal("no kinds are offered")
	}
	first := kinds[0]
	kinds[0].Name = ""
	if got := KindChoices()[0]; got != first {
		t.Fatalf("changing a snapshot changed the next list: got %+v, want %+v", got, first)
	}
}
