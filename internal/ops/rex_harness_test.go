package ops

import "testing"

func TestKindsHandsOutACopy(t *testing.T) {
	kinds := IntegratedAgentKinds()
	if len(kinds) == 0 {
		t.Fatal("no kinds are offered")
	}
	first := kinds[0]
	kinds[0] = ""
	if got := IntegratedAgentKinds()[0]; got != first {
		t.Fatalf("changing a snapshot changed the next list: got %q, want %q", got, first)
	}
}
