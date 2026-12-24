package rexadapter

import (
	"reflect"
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestStartArgsPutsResumeBeforeProfileAndSignal(t *testing.T) {
	start := staffing.MemberStart{
		Kind:   agentkind.FromProfile("test-driver"),
		Args:   []string{"--model", "example"},
		Resume: &staffing.Resume{Args: []string{"resume", "native-id"}, SessionKind: "id", SessionValue: "native-id"},
		Signal: staffing.Signal{Args: []string{"-c", "notify=example"}},
	}
	want := []string{"resume", "native-id", "--model", "example", "-c", "notify=example"}
	program, err := agentcli.Lookup(start.Kind).Plan(agentcli.Invocation{Member: LaunchInput(&start)})
	if err != nil {
		t.Fatal(err)
	}
	if got := program.Command[1:]; !slices.Equal(got, want) {
		t.Fatalf("StartArgs = %v; want %v", got, want)
	}
	if got := start.ToPlan()["args"]; !reflect.DeepEqual(got, []string{"--model", "example"}) {
		t.Fatalf("plan args = %v; want profile args", got)
	}
}
