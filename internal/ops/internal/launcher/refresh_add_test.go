package launcher

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/teststate"
)

func TestRexRefreshPlansNewMembersInTheExistingTab(t *testing.T) {
	f := newRexLaunch(t)
	f.boot(t)
	added := f.member("newcomer")
	f.starts = append(f.starts, added)
	members := []definition.Start{added}
	plan, err := f.RefreshDry(f.starts, "")
	if err != nil || !slices.Equal(plan.Members, []name.AgentName{added.Name}) {
		t.Fatalf("refresh dry = %+v, %v", plan, err)
	}
	f.Observe(func(event Event) {
		if event.Member == added.Name.String() && event.State == i18n.T("progress.mark.start_requested") {
			f.set(t, f.paneOf(added.Name.String()).String()+".status", teststate.LaunchStatus("blocked"))
		}
	})
	if strings.TrimSpace(f.trace(t)) != "" {
		t.Fatalf("dry refresh changed Rex: %s", f.trace(t))
	}
	oldLead := f.paneOf("demo-lead")
	basePause := f.pause
	var waits []time.Duration
	f.WithWaitClock(nil, func(d time.Duration) {
		waits = append(waits, d)
		if len(waits) > 2 || strings.Contains(f.trace(t), "prompt demo-newcomer") {
			t.Fatalf("unexpected waits or early prompt: %v, %s", waits, f.trace(t))
		}
		f.set(t, f.paneOf(added.Name.String()).String()+".status", teststate.LaunchStatus("done"))
		basePause(d)
	})
	f.WithoutNextHint()
	if err := f.Refresh(members, ""); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(waits, []time.Duration{startupWatchStep, startupSettleFor}) ||
		f.paneOf("demo-lead") != oldLead || !f.Received(added.Name.String()) || !f.CreatedPane(added.Name.String()) ||
		strings.Contains(f.out.String(), "hergy reprompt") {
		t.Fatalf("refresh add output = %s, trace = %s", &f.out, f.trace(t))
	}
}

func TestRexRefreshWithoutTeamTabNamesUp(t *testing.T) {
	f := newRexLaunch(t)
	f.boot(t)
	for _, member := range f.starts {
		f.remove(t, f.paneOf(member.Name.String()).String())
	}
	added := f.member("newcomer")
	err := f.Refresh([]definition.Start{added}, "")
	if err == nil || !strings.Contains(err.Error(), "hergy up") ||
		strings.TrimSpace(f.trace(t)) != "" {
		t.Fatalf("refresh without a team tab = %v, trace = %s", err, f.trace(t))
	}
}
