package turns

import (
	"testing"
	"time"
)

func TestPendingWaitsForKnownInputReadiness(t *testing.T) {
	at := time.Unix(100, 0)
	st := &State{Opened: map[string][]Opening{}, Pending: map[string][]Message{"spec": {{From: "dev", Text: "retained"}}}}
	in := Input{At: at, Now: []Agent{{Name: "spec"}}, HookOnly: true}
	if got := st.emptyBox(in); len(got) != 0 || len(st.Pending["spec"]) != 1 {
		t.Fatalf("unknown status drained the box: %+v", got)
	}
	in.Now[0].Status = "idle"
	if got := st.emptyBox(in); len(got) != 1 || len(st.Pending["spec"]) != 0 {
		t.Fatalf("ready status did not deliver: %+v", got)
	}
}
