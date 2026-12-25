package launcher

import (
	"github.com/aq2bq/hergy/internal/staffing"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/staffing/progress"
)

// An agent that asks a human a question while it starts — Claude Code asking
// whether to trust this folder, and then whether to import a parent folder's
// CLAUDE.md — is not a failure: it handed the turn to the person (d-d589). Agent
// refuses the start with agent_not_ready while the agent is blocked, and the
// agent is live under its name. hergy then names the tab and the pane, waits
// with no limit until the member takes input, and goes on with the bootstrap
// prompt. It answers nothing itself, writes no agent setting, and moves no
// focus.

// awaitStartup says once what hergy is waiting on, then waits, with no limit,
// until the member takes input: the person answers in that pane, and hergy goes
// on. A second question in a row (the trust of a folder, then the import of a
// parent's CLAUDE.md) prints nothing more. A member Rex no longer knows ended
// after its question — it was told not to trust the folder, for example — and the
// start failed: the error names the way on.
//
// tabLabel is the label hergy gave the member's tab; a refresh passes none,
// because hergy makes no tab for it, and Rex's own label is read instead.
func (l *Launcher) awaitStartup(member *staffing.MemberStart, next staffing.StartupContinuation, tabLabel string) error {
	name := member.Name.String()
	agent, err := l.driver.Lookup(member.Name)
	if err != nil {
		if staffingrex.Is(err, staffingrex.Gone) {
			return l.endedStartup(member, next)
		}
		return err
	}
	id := agent.TabID
	if id == "" {
		id = l.tabID()
	}
	if tabLabel == "" && id != "" {
		// A refresh starts a member in the tab it already runs in, so the label
		// is Rex's.
		if tabLabel, err = l.labelOfTab(id); err != nil {
			return err
		}
	}
	wait := staffing.StartupWait{StartupContinuation: next, Member: name, Tab: tabLabel, TabID: id,
		Kind: member.Kind.String(), Pane: staffing.PaneRef(l.paneOf(name))}
	l.stage(progress.Step{Stage: progress.AwaitingAnswer, Member: name})
	l.mark(name, progress.Blocked)
	l.waitingAt(member, tabLabel, id)
	// The line is kept for an interrupt: it is printed under the progress
	// report, which a Ctrl-C reads while this wait is still running.
	l.waitOn(&wait)
	defer l.waitOn(nil)
	defer l.waitingAt(nil, "", "")
	l.report(wait)
	var question staffing.StartupQuestion
	for {
		if staffingrex.Is(err, staffingrex.Gone) {
			return l.endedStartup(member, next)
		}
		if err != nil {
			return err
		}
		now := l.now()
		decision := question.Observe(now, staffingrex.MemberReadiness(agent.RexStatus()))
		if decision.Ready {
			l.report(staffing.LaunchNotice{Kind: staffing.StartupResumed, Member: name})
			return nil
		}
		if wait := decision.ReadAt.Sub(now); wait > 0 {
			if err := l.sleeping(wait); err != nil {
				return err
			}
		}
		agent, err = l.driver.Lookup(member.Name)
	}
}

// labelOfTab is Rex's label for one tab, or "" when Rex no longer lists it.
func (l *Launcher) labelOfTab(id string) (string, error) {
	tabs, err := l.driver.Tabs()
	if err != nil {
		return "", err
	}
	for _, tab := range tabs {
		if tab.ID == id {
			return tab.Label.String(), nil
		}
	}
	return "", nil
}

// endedStartup is the failure of a start whose agent ended with the question. The
// wait is over, so the report says where the start stopped rather than that the
// member still waits, and the error names the way on.
func (l *Launcher) endedStartup(member *staffing.MemberStart, next staffing.StartupContinuation) error {
	l.stage(progress.Step{Stage: progress.StartingMember, Member: member.Name.String()})
	l.mark(member.Name.String(), progress.StartRequested)
	return &staffing.StartupEnded{StartupContinuation: next, Member: member.Name.String(), Kind: member.Kind.String()}
}

// waitOn records the line an interrupt prints while hergy waits on a member's
// question, or clears it when the wait is over.
func (l *Launcher) waitOn(wait *staffing.StartupWait) {
	l.mu.Lock()
	l.waiting = wait
	l.mu.Unlock()
}
