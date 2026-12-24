package ops

import (
	"slices"
	"testing"
)

func TestIntegratedAgentKindsReturnsSortedSnapshot(t *testing.T) {
	kinds := IntegratedAgentKinds()
	if len(kinds) == 0 || !slices.IsSorted(kinds) {
		t.Fatalf("integrated kind order = %q", kinds)
	}
	first := kinds[0]
	kinds[0] = ""
	if got := IntegratedAgentKinds()[0]; got != first {
		t.Fatalf("changing a snapshot changed the next list: got %q, want %q", got, first)
	}
}
