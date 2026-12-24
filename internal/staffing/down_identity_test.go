package staffing

import (
	"testing"
	"time"
)

func TestTeamDownCompletionFollowsInvocationAndPane(t *testing.T) {
	original := Invocation{ID: "first-invocation", Pane: "first-pane", Label: "demo-lead", Window: "first-window"}
	launch := Restore(Registration{Ref: "launch", Invocations: map[string]Invocation{original.Label: original}})
	now := time.Unix(100, 0)
	finished, wait := launch.PlanDown().CheckClosed(nil, now, now)
	if wait != 0 || !launch.CanFinishDown(finished) {
		t.Fatal("the original launch must accept its own completed observation")
	}

	for _, tc := range []struct {
		name   string
		change func(*Invocation)
		finish bool
	}{
		{"window changes", func(i *Invocation) { i.Window = "second-window" }, true},
		{"label changes", func(i *Invocation) { i.Label = "demo-renamed" }, true},
		{"invocation changes", func(i *Invocation) { i.ID = "second-invocation" }, false},
		{"pane changes", func(i *Invocation) { i.Pane = "second-pane" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current := original
			tc.change(&current)
			saved := launch.Registration()
			saved.Invocations = map[string]Invocation{current.Label: current}
			if got := Restore(saved).CanFinishDown(finished); got != tc.finish {
				t.Fatalf("CanFinishDown = %t, want %t", got, tc.finish)
			}
		})
	}
}
