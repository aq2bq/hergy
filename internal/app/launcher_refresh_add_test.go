package app_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	launch "github.com/aq2bq/hergy/internal/staffing/rexadapter/launcher"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/staffing/progress"
)

func TestRexApplyPlansNewMembersInTheExistingTab(t *testing.T) {
	f := newRexLaunch(t)
	f.boot(t)
	added := f.member("newcomer")
	f.starts = append(f.starts, added)
	f.useLauncher(3000)
	members := []staffing.MemberStart{added}
	err := f.CheckRefresh(f.starts, "")
	if refusal, ok := errors.AsType[*staffing.MissingPlacementPanes](err); !ok || !slices.Equal(refusal.Members, []string{"newcomer"}) {
		t.Fatalf("refresh preflight = %v, want refusal for newcomer", err)
	}
	f.Observe(func(event launch.Event) {
		if event.Member == added.Name.String() && event.State == progress.StartRequested {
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
	if err := f.ApplyPlacements(members, "", nil); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(waits, []time.Duration{200 * time.Millisecond, time.Second}) ||
		f.paneOf("demo-lead") != oldLead || !f.Received(added.Name.String()) || f.paneOf(added.Name.String()) == "" ||
		strings.Contains(f.out.String(), "hergy reprompt") || strings.Contains(f.out.String(), "next:") {
		t.Fatalf("refresh add output = %s, trace = %s", &f.out, f.trace(t))
	}
	tab := "demo (" + f.tabID() + ")"
	text := f.out.String()
	for _, line := range []string{
		"waiting for permission: demo-newcomer is asking a question while it starts (tab " + tab + ", pane " + f.paneOf("demo-newcomer").String() + ")\n",
		"demo-newcomer answered and started; going on\n",
		"started: demo-newcomer (tab " + tab + ")\n",
	} {
		_, remaining, found := strings.Cut(text, line)
		if !found {
			t.Fatalf("refresh add output is missing or misplaced line %q:\n%s", line, &f.out)
		}
		text = remaining
	}
}

func TestRexApplyWithoutTeamTabNamesUp(t *testing.T) {
	f := newRexLaunch(t)
	f.boot(t)
	for _, member := range f.starts {
		f.remove(t, f.paneOf(member.Name.String()).String())
	}
	added := f.member("newcomer")
	err := f.ApplyPlacements([]staffing.MemberStart{added}, "", nil)
	if err == nil || !strings.Contains(err.Error(), "hergy up") ||
		strings.TrimSpace(f.trace(t)) != "" {
		t.Fatalf("refresh without a team tab = %v, trace = %s", err, f.trace(t))
	}
}

func TestRexRefreshRefusesNewMemberWithoutCreatingPane(t *testing.T) {
	f := newRexLaunch(t)
	f.boot(t)
	added := f.member("newcomer")
	err := f.Refresh([]staffing.MemberStart{added}, "")
	if err == nil || f.paneOf(added.Name.String()) != "" || strings.TrimSpace(f.trace(t)) != "" {
		t.Fatalf("refresh of unplaced member = %v, calls = %s", err, f.trace(t))
	}
}
