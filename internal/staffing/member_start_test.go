package staffing

import (
	"reflect"
	"slices"
	"testing"
)

func TestStartArgsPutsResumeBeforeProfileAndSignal(t *testing.T) {
	start := MemberStart{
		Args:   []string{"--model", "example"},
		Resume: &Resume{Args: []string{"resume", "native-id"}, SessionKind: "id", SessionValue: "native-id"},
		Signal: Signal{Args: []string{"-c", "notify=example"}},
	}
	want := []string{"resume", "native-id", "--model", "example", "-c", "notify=example"}
	if got := start.StartArgs(); !slices.Equal(got, want) {
		t.Fatalf("StartArgs = %v; want %v", got, want)
	}
	if got := start.ToPlan()["args"]; !reflect.DeepEqual(got, []string{"--model", "example"}) {
		t.Fatalf("plan args = %v; want profile args", got)
	}
}
