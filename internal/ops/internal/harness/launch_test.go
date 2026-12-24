package harness

import (
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
)

func TestRexProgramKeepsExecutableBeforeResumeAndHookArgs(t *testing.T) {
	member := &definition.Start{Kind: agentkind.FromProfile("codex"), Args: []string{"--no-alt-screen"},
		Resume: &definition.Resume{Args: []string{"resume", "native-id"}},
		Signal: definition.Signal{Args: []string{"-c", "notify=fixture"}}}
	want := []string{"codex", "resume", "native-id", "--no-alt-screen", "-c", "notify=fixture"}
	if got := directProgram(Invocation{Member: member}).Command; !slices.Equal(got, want) {
		t.Fatalf("rex command = %v; want %v", got, want)
	}
	if got := directProgram(Invocation{Member: &definition.Start{Kind: agentkind.FromProfile("claude")}}).Command; !slices.Equal(got, []string{"claude"}) {
		t.Fatalf("default profile does not start its executable: %v", got)
	}
}
