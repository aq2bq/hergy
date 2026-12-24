package rexdriver

import (
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/rexclient"
)

func TestRexProgramStatusOrder(t *testing.T) {
	at := time.Unix(100, 0)
	owner := rexProcessIdentity{PID: 42, Name: "codex"}
	app := agentkind.ReadRexName("codex")
	kind := agentkind.FromProfile("codex")
	var reports []rexStatus
	for i, state := range []string{"blocked", "working", "error", "idle", "done", "future", ""} {
		reports = append(reports, rexStatus{State: state, status: rexclient.ParseStatus(state),
			App: app, Owner: owner, Updated: at.Add(time.Duration(i) * time.Second)})
	}
	for _, tc := range []struct {
		from int
		want string
	}{
		{0, "blocked"}, {1, "working"}, {2, "error"}, {3, "done"}, {4, "done"}, {5, ""},
	} {
		if got := matchRexStatus(rexProcess{Foreground: owner}, reports[tc.from:], kind).State; got != tc.want {
			t.Errorf("reports from %q chose %q, want %q", reports[tc.from].State, got, tc.want)
		}
	}
}
