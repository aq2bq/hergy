package agentcli

import (
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
)

func TestRexProgramKeepsExecutableBeforeResumeAndHookArgs(t *testing.T) {
	member := &staffing.MemberStart{Kind: agentkind.FromProfile("codex"), Args: []string{"--no-alt-screen"},
		Resume: &staffing.Resume{Args: []string{"resume", "native-id"}},
		Signal: staffing.Signal{Args: []string{"-c", "notify=fixture"}}}
	want := []string{"codex", "resume", "native-id", "--no-alt-screen", "-c", "notify=fixture"}
	if got := directProgram(Invocation{Member: member}).Command; !slices.Equal(got, want) {
		t.Fatalf("rex command = %v; want %v", got, want)
	}
	if got := directProgram(Invocation{Member: &staffing.MemberStart{Kind: agentkind.FromProfile("claude")}}).Command; !slices.Equal(got, []string{"claude"}) {
		t.Fatalf("default profile does not start its executable: %v", got)
	}
}
