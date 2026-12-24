package agentcli

import "testing"

func TestIntegratedKindsFollowsDriverTable(t *testing.T) {
	kinds := IntegratedKinds()
	if len(kinds) != len(drivers) {
		t.Fatalf("got %d choices for %d drivers", len(kinds), len(drivers))
	}
	for i, driver := range drivers {
		if kinds[i] != driver.name {
			t.Errorf("choice %d = %q, want %q", i, kinds[i], driver.name)
		}
	}
}
