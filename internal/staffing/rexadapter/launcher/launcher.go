// Package launcher drives a boot, a reprompt, a refresh, a hire or a down
// through Rex and records how far it got.
package launcher

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"

	domainname "github.com/aq2bq/hergy/internal/domain/name"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/layout"

	"github.com/aq2bq/hergy/internal/staffing/progress"
	"github.com/aq2bq/hergy/internal/staffing/statefile/sessionlog"
	"github.com/aq2bq/hergy/internal/words"
)

// PaneOperations inspects, focuses, and closes panes in one team instance.
type PaneOperations struct {
	starts       []staffing.MemberStart
	teamInstance domainname.Seen
	timeout      int
	driver       PaneTerminal
	// ctx stops a wait when the caller that asked for the operation goes away.
	ctx       context.Context
	observe   func(Event)
	sessions  *sessionlog.Recorder
	workspace string

	// The name-release wait has a test clock so ordering does not depend on sleeps.
	now   func() time.Time
	pause func(time.Duration)

	// The mutex protects progress and the startup question, which an
	// interrupt may read while the operation is still running.
	mu       sync.Mutex
	progress *progress.Progress
	waiting  *staffing.StartupWait
}

// OnPanes builds the pane operations for an existing team instance.
func OnPanes(starts []staffing.MemberStart, teamInstance domainname.Seen, driver PaneTerminal, timeoutMS int) *PaneOperations {
	return &PaneOperations{
		starts:       starts,
		teamInstance: teamInstance,
		timeout:      timeoutMS,
		driver:       driver,
		now:          time.Now,
		pause:        time.Sleep,
		progress:     progress.Start(namesOf(starts)),
	}
}

// Launcher starts agents and submits prompts during one operation.
type Launcher struct {
	*PaneOperations
	project    domainplace.Project
	terminal   Terminal
	boot       StartWorkspace
	wsLabel    string
	beforeBoot func(workspace, label string) (Terminal, error)
	prompt     PromptRecording
	receipts   map[string]staffing.ReceiptResult
	// noNext drops the "next: hergy reprompt --all" line a refresh prints after
	// adding a member: apply is the caller that hands the lineup itself, so the
	// command line it suggests would be wrong (d-36ef).
	noNext bool
	// watcher is the command a boot runs in the strip under the members: hergy
	// turns, the watcher that hands each stopped member's turn on (r-bc26,
	// d-90e0, d-5b60). Nil runs none.
	watcher []string

	// failedMember is the member whose start was last asked for, and started the
	// members whose start and prompt got through: a start that stops partway
	// says both (d-5f02).
	failedMember string
	started      []string
	// strip is the watcher's pane and tabRows the tab's rows when the strip was
	// cut, for trimStripAgain; empty when the rows could not be read.
	strip   domainname.PaneID
	tabRows int
}

// On builds a launcher with the operation's prompt recording. The project is
// the absolute path used by recovery commands.
func On(starts []staffing.MemberStart, teamInstance domainname.Seen, project domainplace.Project, h Terminal, timeoutMS int, recording PromptRecording) *Launcher {
	l := &Launcher{
		PaneOperations: OnPanes(starts, teamInstance, h, timeoutMS),
		project:        project,
		terminal:       h,
		receipts:       make(map[string]staffing.ReceiptResult),
	}
	if recording.Now == nil {
		recording.Now = func() time.Time { return l.now() }
	}
	if recording.SaveFailed == nil {
		recording.SaveFailed = func(error) {}
	}
	l.prompt = recording
	return l
}

// ErrCancelled is a start stopped by its caller while the launcher was waiting:
// the panes hergy made are left as they are, for down to put away.
var ErrCancelled = errors.New("launcher: cancelled")

// Event is one step of an operation as the headquarters reads it: the stage the
// launcher moved to, a member's state, a pane, or a wait on a member's startup
// question (d-d589).
type Event struct {
	Stage     progress.Step
	Report    staffing.OperationReport
	Member    string
	State     progress.MemberState
	Pane      domainname.PaneID
	TabID     string
	Workspace string
	// Waiting is set while the launcher waits on a member's question, and nil
	// when the wait is over.
	Waiting *Waiting
	// CreatedTab is the label of the tab the launcher just made, and
	// CreatedPanes is how many panes a boot made in it: the lines a screen can
	// keep as finished rather than as a step in progress (r-5b96 audit 9).
	CreatedTab   string
	CreatedPanes int
}

// Waiting is where a person answers a member's startup question.
type Waiting struct {
	Member    string
	Agent     string
	Workspace string
	Tab       string
	Pane      string
}

// WithWatcher makes a boot run command in a strip under the members, as the
// team instance's watcher (hergy turns <team>). It returns the launcher.
func (l *Launcher) WithWatcher(command []string) *Launcher {
	l.watcher = command
	return l
}

// WithContext stops the wait when ctx is done.
func (l *PaneOperations) WithContext(ctx context.Context) {
	l.ctx = ctx
}

// WithSessions attaches the run whose members and workers this operation owns.
func (l *PaneOperations) WithSessions(recorder *sessionlog.Recorder) {
	l.sessions = recorder
}

// Observe hands each step to fn, for a caller that shows the progress while the
// operation runs (the headquarters or the CLI).
func (l *PaneOperations) Observe(fn func(Event)) {
	l.observe = fn
}

// WorkspaceID is the workspace the tab was made in, set once Boot or BootIn
// creates it.
func (l *Launcher) WorkspaceID() string { return l.workspace }

// WorkspaceLabel is that workspace's label, when Rex could be read.
func (l *Launcher) WorkspaceLabel() string { return l.wsLabel }

// OnBoot requires the run's driver only after preflight is complete.
func OnBoot(starts []staffing.MemberStart, teamInstance domainname.Seen, project domainplace.Project, start StartWorkspace, timeout int, recording PromptRecording) *Launcher {
	l := On(starts, teamInstance, project, nil, timeout, recording)
	l.boot = start
	return l
}

// BeforeBoot installs the reservation made after preflight and before placement.
func (l *Launcher) BeforeBoot(fn func(workspace, label string) (Terminal, error)) {
	l.beforeBoot = fn
}

// CreatedInstanceTab includes a tab whose root pane could not subsequently be read.
func (l *Launcher) CreatedInstanceTab() bool { return l.tabID() != "" }

// Boot creates the team instance tab, lays out the panes, starts the agents and submits
// the bootstrap prompts. up is the hergy up the person typed, printed as the way
// on when a member's question stops the boot.
func (l *Launcher) Boot(up string) error {
	return l.BootIn(l.boot.SessionID(), up)
}

// BootIn boots the team instance in one workspace, chosen by the caller: the headquarters
// starts a team instance in a workspace a person picked, which is not the one hergy runs
// in (d-73fc). The preflight's own workspace is not read here.
func (l *Launcher) BootIn(workspace, up string) error {
	members := l.starts
	if err := l.preflightIn(workspace, members, l.boot.PaneLabels); err != nil {
		return err
	}
	l.workspace = workspace
	if space, err := l.boot.Workspace(workspace); err == nil {
		l.wsLabel = space.Label
	}
	if l.beforeBoot != nil {
		driver, err := l.beforeBoot(workspace, l.wsLabel)
		if err != nil {
			return err
		}
		l.terminal, l.driver = driver, driver
	}
	for i := range members {
		l.prepareInstructions(&members[i])
	}
	root, err := l.createTab(workspace, &members[0], l.teamTabLabel(), nil)
	if err != nil {
		return err
	}
	if l.watcher != nil {
		// The watcher's strip is cut off the bottom before the members are laid
		// out above it, so the members' layout is the one it always was.
		if err := l.startWatcher(root, &members[0]); err != nil {
			l.report(staffing.WatcherFailed{Instance: l.teamInstance.String(), Cause: err})
		}
	}
	l.stage(progress.Step{Stage: progress.CreatingPanes})
	for _, step := range layout.Plan(namesOf(members), 0) {
		if err := l.layOut(step); err != nil {
			return err
		}
	}
	l.trimStripAgain()
	l.notify(Event{CreatedPanes: len(members), Workspace: l.workspace})
	next := staffing.StartupUp{Instance: l.teamInstance.String(), Command: up}
	var undelivered []error
	for i := range members {
		if err := l.start(&members[i], next, l.teamTabLabel(), ""); err != nil {
			if !IsUndelivered(err) {
				return err
			}
			undelivered = append(undelivered, err)
		}
	}
	if err := errors.Join(undelivered...); err != nil {
		return err
	}
	if l.sessions != nil {
		l.sessions.Booted(members)
	}
	l.report(staffing.BootCompleted{Instance: l.teamInstance.String(), TabID: l.tabID()})
	l.report(staffing.BootPromptsSubmitted{})
	return nil
}

// watcherRows is how many rows the watcher's strip asks for under the members:
// the band's three lines and one spare (r-4e04, d-1a54ca); Rex gives no pane
// fewer rows than its own smallest (6, measured 2026-11-09), and the strip
// takes that. watcherRatio is the share the members keep when the tab's rows
// cannot be read (d-5b60).
const (
	watcherRows  = 4
	watcherRatio = 0.85
	// settleStep and settleTries bound the wait for Rex's layout after the
	// split: the rows a pane reports right after it is cut change for a moment
	// (measured 2026-11-09: 17, then 2), so they are read until two readings agree.
	settleStep  = 100 * time.Millisecond
	settleTries = 10
)

// WatcherPane is the name of the pane a team instance's watcher runs in: "<team>-turns",
// named for the team instance like a member's pane, so down closes it with the rest.
func WatcherPane(teamInstance domainname.Seen) domainname.PaneName { return teamInstance.Watcher() }

// startWatcher cuts the strip under the first member's pane, names it, and runs
// the watcher there. The strip keeps the project's directory and the member's
// environment (the same hergy, the same settings). The tab's rows are read
// from the first pane before the cut; the strip is asked for at watcherRows,
// and what the cut left over is moved back up to the members (stripMove).
func (l *Launcher) startWatcher(root domainname.PaneID, first *staffing.MemberStart) error {
	tabRows, rowsErr := l.terminal.PaneRows(root)
	strip := rexadapter.WatchStrip{Name: WatcherPane(l.teamInstance), Command: l.watcher, Cwd: first.Cwd, Env: first.Env, Share: membersShare(tabRows, rowsErr)}
	var pane domainname.PaneID
	err := l.terminal.StartWatcher(root, strip, func(id domainname.PaneID) {
		pane = id
		if rowsErr == nil {
			l.strip, l.tabRows = id, tabRows
		}
		l.trimStrip(id, tabRows, rowsErr)
	})
	if err != nil {
		return err
	}
	l.report(staffing.WatcherStarted{Instance: l.teamInstance.String(), Pane: staffing.PaneRef(pane)})
	return nil
}

// trimStripAgain trims the strip once more after the members' panes are laid
// out: Rex shares the tab out again at each cut (measured 2026-11-09: a
// 6-row strip stood at 24 rows once two more panes were made), so the last
// word is said when the layout is whole. It says what the strip keeps.
func (l *Launcher) trimStripAgain() {
	if l.strip == "" {
		return
	}
	if rows := l.trimStrip(l.strip, l.tabRows, nil); rows > 0 {
		l.report(staffing.WatcherSized{Pane: staffing.PaneRef(l.strip), Rows: rows})
	}
}

// trimStrip moves the boundary above the strip until the strip keeps
// watcherRows, or Rex says it moves no more (its smallest pane), reading the
// strip's rows once they settle. It answers the rows the strip keeps, or 0
// when they could not be read; a Rex that cannot resize leaves the strip as
// the cut made it, and the watcher runs the same.
func (l *Launcher) trimStrip(pane domainname.PaneID, tabRows int, rowsErr error) int {
	if rowsErr != nil || tabRows <= 0 {
		return 0
	}
	rows := l.settledRows(pane)
	for range 3 {
		move := stripMove(rows, tabRows)
		if move <= 0 {
			break
		}
		changed, err := l.terminal.Resize(pane, "down", move)
		if err != nil || !changed {
			break
		}
		rows = l.settledRows(pane)
	}
	return rows
}

// settledRows reads a pane's rows until two readings agree, or the tries run
// out; 0 when Rex cannot say.
func (l *Launcher) settledRows(pane domainname.PaneID) int {
	last := -1
	for range settleTries {
		rows, err := l.terminal.PaneRows(pane)
		if err != nil {
			return 0
		}
		if rows == last {
			return rows
		}
		last = rows
		if err := l.sleeping(settleStep); err != nil {
			return rows
		}
	}
	return last
}

// membersShare is the share of the tab the members keep above the strip when
// the strip has watcherRows and its split line; without the tab's rows, the
// old share.
func membersShare(tabRows int, err error) float64 {
	if err != nil || tabRows <= 2*(watcherRows+1) {
		return watcherRatio
	}
	return float64(tabRows-watcherRows-1) / float64(tabRows)
}

// stripMove is how far down the boundary moves, as a share of the tab, so a
// strip of rows keeps watcherRows: nothing when it already does or the rows
// are unknown.
func stripMove(rows, tabRows int) float64 {
	if rows <= watcherRows || tabRows <= 0 {
		return 0
	}
	return float64(rows-watcherRows) / float64(tabRows)
}

// teamTabLabel is the label of the team instance's tab: the team instance's own name, and nothing
// else. A team instance booted with --as is called by that name there, and the team instance
// template it was booted from is not written into the label but read from this
// machine's launch record when a command needs it (d-a72d): the tab is what a
// person reads, and the template is hergy's business.
func (l *PaneOperations) teamTabLabel() string { return l.teamInstance.String() }

// Reprompt re-submits the bootstrap prompt to idle agents, keeping each one's
// conversation. It starts nothing.
func (l *Launcher) Reprompt(members []staffing.MemberStart, preambles map[string]i18n.AgentText) error {
	// Resolve every selected name before sending anything; never prompt a working agent.
	for _, member := range members {
		l.stage(progress.Step{Stage: progress.CheckingMember, Member: member.Name.String()})
		agent, err := l.driver.Lookup(member.Name)
		if err != nil {
			return err
		}
		if err := agent.Check(member.Name.String(), member.Kind); err != nil {
			return err
		}
		if agent.PaneID == "" {
			return i18n.Errorf("error.missing_rex_block", member.Name.String())
		}
		l.place(member.Name.String(), agent.PaneID)
	}
	var undelivered []error
	var report staffing.ResendReport
	for i := range members {
		member := &members[i]
		pane := l.paneOf(member.Name.String())
		l.stage(progress.Step{Stage: progress.RecheckingMember, Member: member.Name.String()})
		agent, err := l.driver.Lookup(pane)
		if err != nil {
			return err
		}
		if err := agent.Check(member.Name.String(), member.Kind); err != nil {
			return err
		}
		err = l.submit(member, pane, staffing.PromptResend, preambles[member.Name.String()])
		report.Record(member.Name.String(), err)
		if err != nil {
			if !IsUndelivered(err) {
				return err
			}
			undelivered = append(undelivered, err)
			continue
		}
	}
	if notice, ok := report.Notice(); ok {
		l.report(notice)
	}
	return errors.Join(undelivered...)
}

// Refresh is the launcher shared by apply and the standalone refresh command.
// It restarts selected members and, for apply, gives a pane to a member the
// template has and hergy has none for. For a member with an existing pane,
// hergy places a new pane at the same position, closes the old one and starts
// the replacement agent. A member with no pane
// at all is added to the running team: hergy makes a pane for it in the team instance's tab
// and starts it there, the way a boot makes one member's pane, with the same
// bootstrap prompt and the same wait on a startup question (d-36ef); the other
// members are left alone. Either way the conversation starts empty, and the
// settings are read again first, so an edited profile, kind, args or prompt takes
// effect. selfPane is the pane hergy itself runs in: a member there cannot be
// restarted, because stopping it would stop hergy before it could start the agent
// again. It checks every selected member before it stops, starts or makes any
// pane, so one member that is not idle or done, is hergy's own, or whose pane is
// busy stops the whole command with nothing changed.
//
// The standalone refresh command refuses members with no pane before calling
// this launcher. A team instance that is not running has no tab to add a member to, and
// this launcher starts no team: it refuses and names hergy up, as it always has.
func (l *Launcher) Refresh(members []staffing.MemberStart, selfPane domainname.PaneID) error {
	return l.applyPlacements(members, selfPane, false, nil)
}

// ApplyPlacements applies the start and refresh parts of a template change.
func (l *Launcher) ApplyPlacements(members []staffing.MemberStart, selfPane domainname.PaneID, preambles map[string]i18n.AgentText) error {
	return l.applyPlacements(members, selfPane, true, preambles)
}

func (l *Launcher) applyPlacements(members []staffing.MemberStart, selfPane domainname.PaneID, allowStart bool, preambles map[string]i18n.AgentText) error {
	targets, tab, err := l.checkTargets(members, selfPane, allowStart)
	if err != nil {
		return err
	}
	if refused := placementChecks(targets).Refusal(l.teamInstance, allowStart); refused != nil {
		return refused
	}
	report := staffing.PlacementReport{Instance: l.teamInstance.String(), Tab: tab.label, TabID: tab.id, SuggestResend: !l.noNext}
	var undelivered []error
	from, depth := tab.from, 0
	for _, target := range targets {
		resume := target.member.Resume
		keepsConversation := resume != nil && resume.Replaces != (staffing.AgentRef{})
		if !target.makesPane() {
			var preamble i18n.AgentText
			if keepsConversation {
				preamble = preambles[target.member.Name.String()]
			}
			err := l.restart(target, selfPane, staffing.StartupRefresh{}, preamble)
			if err != nil {
				if !IsUndelivered(err) {
					return err
				}
				undelivered = append(undelivered, err)
			}
			report.Record(target.member.Name.String(), target.action, err, "")
			if from == target.pane {
				from = l.paneOf(target.member.Name.String())
			}
			continue
		}
		if keepsConversation {
			return staffing.ErrRunChanged
		}
		err := l.addMember(target.member, from, layout.Direction(depth), tab.label)
		if err != nil {
			if !IsUndelivered(err) {
				return err
			}
			undelivered = append(undelivered, err)
		}
		// The member added before is the pane the next one is split from, so a
		// second new member does not halve the pane the team instance was using.
		from, depth = l.paneOf(target.member.Name.String()), depth+1
		report.Record(target.member.Name.String(), target.action, err, l.receiptOf(target.member.Name.String()))
	}
	for _, notice := range report.Notices() {
		l.report(notice)
	}
	return errors.Join(undelivered...)
}

// WithoutNextHint says the caller goes on with the members a refresh adds, so a
// refresh prints no "next: hergy reprompt --all" line (apply): the next command
// it would name is the one the caller is already doing (d-36ef).
func (l *Launcher) WithoutNextHint() *Launcher {
	l.noNext = true
	return l
}

// CheckRefresh checks every target before a refresh, including for --dry.
// Resolving the tab a missing member would need preserves that refusal's
// priority before Staffing reports the members that need a pane.
func (l *PaneOperations) CheckRefresh(members []staffing.MemberStart, selfPane domainname.PaneID) error {
	targets, _, err := l.checkTargets(members, selfPane, true)
	if err != nil {
		return err
	}
	if refused := placementChecks(targets).Refusal(l.teamInstance, false); refused != nil {
		return refused
	}
	return nil
}

func placementChecks(targets []refreshTarget) staffing.PlacementChecks {
	checks := make(staffing.PlacementChecks, 0, len(targets))
	for _, target := range targets {
		checks = append(checks, staffing.PlacementCheck{
			Name: target.member.Name.Observation(), Short: target.member.Short.String(), Action: target.action,
		})
	}
	return checks
}

// Focus moves the focus to one member's pane, so a person can answer it there.
// It changes nothing else.
func (l *PaneOperations) Focus(member *staffing.MemberStart) error {
	if err := l.driver.Focus(member.Name); err != nil {
		return err
	}
	l.report(staffing.MemberFocused{Member: member.Name.String()})
	return nil
}

// refreshTarget is one member the shared launcher acts on: its pane, and whether
// an agent is live there. A member with no live agent is started again in the
// pane hergy named for it, when that pane is at its shell. A member with no pane
// at all is one hergy has not run yet: when apply adds it, the launcher makes it
// a pane in the team instance's tab (d-36ef), and pane is empty.
type refreshTarget struct {
	action staffing.Action
	member *staffing.MemberStart
	pane   domainname.PaneID
	live   bool
}

// makesPane is whether apply would give the member a new pane.
func (t refreshTarget) makesPane() bool { return t.action == staffing.Start }

// teamTab is the tab hergy made for the team instance, read when a refresh gives a member a
// pane: the tab the pane is made in, its label, and the pane the first new pane is
// split from.
type teamTab struct {
	id    string
	label string
	from  domainname.PaneID
}

// checkTargets reads every selected member and refuses the whole command unless
// each one can be restarted or given a pane: live and idle or done, not live with
// a named pane still at the shell, or with no pane at all, which the team instance's tab
// takes. A member in hergy's own pane is refused. When a member has no pane the
// team instance's tab is read here too, so a team instance that is not running refuses the command
// before anything is stopped or made. Nothing is stopped, started or made until
// every member passes.
func (l *PaneOperations) checkTargets(members []staffing.MemberStart, selfPane domainname.PaneID, allowStart bool) ([]refreshTarget, teamTab, error) {
	targets := make([]refreshTarget, 0, len(members))
	for i := range members {
		member := &members[i]
		l.stage(progress.Step{Stage: progress.CheckingMember, Member: member.Name.String()})
		agent, found, err := rexadapter.Optional(l.driver.Lookup(member.Name))
		if err != nil {
			return nil, teamTab{}, err
		}
		if !found {
			target, err := l.deadTarget(member, selfPane)
			if err != nil {
				return nil, teamTab{}, err
			}
			targets = append(targets, target)
			continue
		}
		// No kind check here: the settings were just read again, and the live
		// agent still runs the kind those settings had before the edit.
		if err := agent.CheckLive(member.Name.String()); err != nil {
			return nil, teamTab{}, err
		}
		if agent.PaneID == "" {
			return nil, teamTab{}, i18n.Errorf("error.missing_rex_block", member.Name.String())
		}
		if err := checkReplacementPane(member, agent.PaneID, selfPane, false); err != nil {
			return nil, teamTab{}, err
		}
		l.place(member.Name.String(), agent.PaneID)
		targets = append(targets, refreshTarget{member: member, pane: agent.PaneID, live: true})
	}
	for i := range targets {
		targets[i].action = staffing.PlacementAction(staffing.PaneRef(targets[i].pane), allowStart)
	}
	for _, target := range targets {
		if !target.makesPane() {
			continue
		}
		tab, err := l.teamTab(target.member)
		if err != nil {
			return nil, teamTab{}, err
		}
		return targets, tab, nil
	}
	return targets, teamTab{}, nil
}

// deadTarget finds the pane hergy named after a member that has no live agent.
// The member can be started again only when that pane is still there and its
// foreground process is the shell; a pane that is gone is a member hergy has not
// run, which apply gives a pane to, and one that runs something hergy did not
// start is refused, because refresh must not take it over.
func (l *PaneOperations) deadTarget(member *staffing.MemberStart, selfPane domainname.PaneID) (refreshTarget, error) {
	pane, err := l.driver.FindPane(member.Name)
	if err != nil {
		return refreshTarget{}, err
	}
	if pane == "" {
		return refreshTarget{member: member}, nil
	}
	if err := checkReplacementPane(member, pane, selfPane, false); err != nil {
		return refreshTarget{}, err
	}
	vacant, err := l.driver.Vacant(pane)
	if err != nil {
		return refreshTarget{}, err
	}
	if err := checkReplacementPane(member, pane, selfPane, !vacant); err != nil {
		return refreshTarget{}, err
	}
	l.place(member.Name.String(), pane)
	return refreshTarget{member: member, pane: pane, live: false}, nil
}

func checkReplacementPane(member *staffing.MemberStart, pane, caller domainname.PaneID, occupied bool) error {
	switch staffing.CheckReplacementPane(staffing.PaneRef(pane), staffing.PaneRef(caller), occupied) {
	case staffing.ReplacementOwnPane:
		return ownPaneReplacementError(member)
	case staffing.ReplacementBusyPane:
		return words.Errorf("refresh.busy-pane", i18n.English, member.Name.String(), pane)
	default:
		return nil
	}
}

func ownPaneReplacementError(member *staffing.MemberStart) error {
	return words.Errorf("refresh.own-pane", i18n.English, member.Name.String())
}

// teamTab finds the tab hergy made for this team instance, and the pane a first new pane
// is split from: the first pane in the tab that Rex lists. A team instance whose tab is
// not there, or whose tab has no pane to split, is refused, and hergy up is named:
// refresh starts no team instance, as before.
func (l *PaneOperations) teamTab(member *staffing.MemberStart) (teamTab, error) {
	tabs, err := l.driver.Tabs()
	if err != nil {
		return teamTab{}, err
	}
	for _, tab := range tabs {
		if tab.Label.String() != l.teamInstance.String() {
			continue
		}
		panes, err := l.driver.Panes()
		if err != nil {
			return teamTab{}, err
		}
		for _, pane := range panes {
			if pane.TabID == tab.ID {
				return teamTab{id: tab.ID, label: tab.Label.String(), from: pane.ID}, nil
			}
		}
	}
	return teamTab{}, words.Errorf("refresh.no-team-pane", i18n.English, member.Name.String())
}

// addMember makes one member's pane in the team instance's tab and starts the member in it,
// the way a boot makes each member of its plan: the pane is split from another
// pane in the tab and named after the member, then the agent is started and the
// bootstrap prompt submitted. A startup question is waited on as a boot waits.
func (l *Launcher) addMember(member *staffing.MemberStart, from domainname.PaneID, direction, tabLabel string) error {
	l.prepareInstructions(member)
	l.stage(progress.Step{Stage: progress.CreatingPanes})
	pane, err := l.terminal.SplitApplyMember(from, direction, member)
	if err != nil {
		return err
	}
	l.place(member.Name.String(), pane)
	if err := l.namePane(member.Name.String()); err != nil {
		return err
	}
	return l.start(member, staffing.StartupRefresh{}, tabLabel, "")
}

// restart replaces this run's block in place and bootstraps its replacement.
func (l *Launcher) restart(target refreshTarget, caller domainname.PaneID, next staffing.StartupContinuation, preamble i18n.AgentText) error {
	member, pane := target.member, target.pane
	if member.Instructions == nil {
		l.prepareInstructions(member)
	}
	var failed func()
	if l.sessions != nil {
		failed = l.sessions.BeforeClose(l.driver, member.Name.Observation(), pane, member.From.String() != "")
	}
	replacement, err := l.terminal.ReplaceBlock(pane, caller, member, target.live)
	if err != nil {
		l.mu.Lock()
		l.failedMember = member.Name.String()
		l.mu.Unlock()
		if failed != nil {
			failed()
		}
		if errors.Is(err, staffing.ErrReplacementOwnPane) {
			return ownPaneReplacementError(member)
		}
		return err
	}
	l.place(member.Name.String(), replacement)
	return l.start(member, next, "", preamble)
}

// waitDownPanes rereads the registered panes until the closing scope is gone.
func (l *PaneOperations) waitDownPanes(deadline time.Time, caller domainname.PaneID, worker staffing.Down, only []staffing.PaneRef,
	timeoutError func([]staffing.DownPlacement) *staffing.DownTimeout) (staffing.LaunchDown, error) {
	for {
		plan, panes, err := l.driver.DownInventory()
		if err != nil {
			return staffing.IncompleteDown(staffing.PaneClose{Result: staffing.CloseUnreadable}), err
		}
		refs := make([]staffing.PaneRef, len(panes))
		for i, pane := range panes {
			refs[i] = staffing.PaneRef(pane.ID)
		}
		scope := staffing.DownWaitScope{Worker: worker, Only: only, Keep: staffing.PaneRef(caller)}
		plan, indexes := scope.Observed(plan, refs)
		visible := make([]staffing.PaneRef, 0, len(indexes))
		remaining := make([]staffing.DownPlacement, 0, len(indexes))
		for _, i := range indexes {
			visible = append(visible, refs[i])
			remaining = append(remaining, staffing.DownPlacement{Pane: refs[i], Name: panes[i].Label, Tab: panes[i].TabID})
		}
		result, wait := plan.CheckClosed(visible, l.now(), deadline)
		if wait > 0 {
			l.pause(wait)
			continue
		}
		if result.TimedOut() {
			return result, timeoutError(remaining)
		}
		return result, nil
	}
}

// WithDownClock supplies a clock for confirming that down closed its panes.
func (l *PaneOperations) WithDownClock(now func() time.Time, pause func(time.Duration)) {
	if pause == nil {
		pause = func(step time.Duration) {
			timer := time.NewTimer(step)
			defer timer.Stop()
			select {
			case <-l.ctx.Done():
			case <-timer.C:
			}
		}
	}
	l.WithWaitClock(now, pause)
}

// WithWaitClock supplies the clock for waits on terminal observations.
// Nil functions retain the real clock and wait.
func (l *PaneOperations) WithWaitClock(now func() time.Time, pause func(time.Duration)) {
	if now != nil {
		l.now = now
	}
	if pause != nil {
		l.pause = pause
	}
}

// Hire starts one worker in a tab of its own, so the team instance layout stays as booted.
func (l *Launcher) Hire(worker *staffing.MemberStart, task string, now func() time.Time) error {
	l.progress = progress.Start([]string{worker.Name.String()})
	workspace := l.terminal.SessionID()
	if err := l.preflightIn(workspace, []staffing.MemberStart{*worker}, l.terminal.PaneLabels); err != nil {
		return err
	}
	label := domainname.RunningNames(domainname.InstanceFromObservation(l.teamInstance)).WorkerTab(worker.Short.String())
	hire := staffing.Hire{Name: worker.Name.String(), From: worker.From.String(), Purpose: worker.Purpose, Tab: label, Time: now()}
	pane, err := l.createTab(workspace, worker, label, &hire)
	if err != nil {
		return err
	}
	l.mark(worker.Name.String(), progress.PaneCreated)
	if err := l.terminal.Rename(pane, worker.Name); err != nil {
		return err
	}
	if err := l.start(worker, staffing.StartupHire{}, label, ""); err != nil {
		if missing, ok := errors.AsType[*Undelivered](err); ok {
			missing.Recovery = hireRetry(l.project.String(), l.teamInstance.String(), worker, task)
		}
		return err
	}
	l.report(staffing.WorkerHired{Member: worker.Name.String(), TabID: l.tabID()})
	return nil
}

// downTarget is one pane hergy down acts on: the name to report, its pane,
// whether the pane belongs to a hired worker, whether no agent runs in it, and
// whether it is the pane hergy itself runs in.
type downTarget struct {
	name   domainname.Seen
	pane   domainname.PaneID
	worker bool
	plan   staffing.Down
	// stopped is whether no agent runs in the pane: the pane hergy named after a
	// member or a worker, whose agent never started or has ended. A pane that has
	// no name at all is not a target.
	stopped bool
	self    bool
}

// DownWorker closes a hire's panes and may close its empty tab. A missing
// registration uses the legacy observations of the worker's tab.
func (l *PaneOperations) DownWorker(label domainname.Seen, selfPane domainname.PaneID, dry bool, plan staffing.Down) (staffing.DownExecution, error) {
	var execution staffing.DownExecution
	observed, ok := label.WorkerIn(l.teamInstance)
	if !ok {
		return execution, i18n.Errorf("error.worker_not_running", label)
	}
	name := observed.Agent()
	tabs, err := l.driver.Tabs()
	if err != nil {
		return execution, err
	}
	tab, found := tabOf(tabs, label)
	if !found && !plan.Valid() {
		return execution, i18n.Errorf("error.worker_not_running", name)
	}
	targets, hasOtherPane, err := l.workerDownPanes(tab.ID, name, plan)
	if err != nil {
		return execution, err
	}
	refs := make([]staffing.PaneRef, len(targets))
	for i, target := range targets {
		refs[i] = staffing.PaneRef(target.pane)
	}
	for _, i := range staffing.PaneCloseOrder(refs, staffing.PaneRef(selfPane)) {
		target := targets[i]
		target.self = target.pane == selfPane
		if err := l.closePane(&execution, target, dry); err != nil {
			execution.Outcome = refusedClose(target.pane)
			return execution, err
		}
	}
	var tabClosed bool
	if staffing.WorkerTabClose(found, hasOtherPane) {
		tabClosed, err = l.closeWorkerTab(tab, name, dry, plan)
		if err != nil {
			return execution, err
		}
	}
	if !dry {
		only := append([]staffing.PaneRef{}, refs...)
		if plan.Valid() {
			only = append([]staffing.PaneRef{}, plan.Panes()...)
		}
		deadline := l.now().Add(time.Duration(l.timeout) * time.Millisecond)
		execution.Outcome, err = l.waitDownPanes(deadline, "", plan, only, func(panes []staffing.DownPlacement) *staffing.DownTimeout {
			return staffing.WorkerTimeout(name, l.timeout, panes)
		})
		if err != nil {
			return execution, err
		}
	}
	l.report(execution.WorkerSummary(name, dry, tabClosed))
	return execution, nil
}

func refusedClose(pane domainname.PaneID) staffing.LaunchDown {
	return staffing.IncompleteDown(staffing.PaneClose{Pane: staffing.PaneRef(pane), Result: staffing.CloseRefused})
}

func (l *PaneOperations) workerDownPanes(window string, name domainname.Seen, plan staffing.Down) ([]downTarget, bool, error) {
	if !plan.Valid() {
		return l.workerPanesIn(window, name)
	}
	_, panes, err := l.driver.DownInventory()
	if err != nil {
		return nil, false, err
	}
	visible := make([]staffing.DownPlacement, len(panes))
	for i, pane := range panes {
		visible[i] = staffing.DownPlacement{Pane: staffing.PaneRef(pane.ID), Tab: pane.TabID}
	}
	indexes, hasOtherPane := plan.ObservedWorkerPanes(visible, window)
	targets := make([]downTarget, 0, len(indexes))
	for _, i := range indexes {
		targets = append(targets, downTarget{name: name, pane: panes[i].ID, worker: true, plan: plan})
	}
	return targets, hasOtherPane, nil
}

// workerPanesIn reads the observations needed by a legacy worker close.
func (l *PaneOperations) workerPanesIn(tabID string, name domainname.Seen) ([]downTarget, bool, error) {
	agents, err := l.driver.LiveAgents()
	if err != nil {
		return nil, false, err
	}
	_, panes, err := l.driver.DownInventory()
	if err != nil {
		return nil, false, err
	}
	visible := make([]staffing.DownPlacement, len(panes))
	for i, pane := range panes {
		visible[i] = staffing.DownPlacement{Pane: staffing.PaneRef(pane.ID), Name: pane.Label, Tab: pane.TabID}
	}
	planned, hasOtherPane := staffing.LegacyWorkerPanes(tabID, name, visible, downAgentPlacements(agents))
	targets := make([]downTarget, 0, len(planned))
	for _, pane := range planned {
		targets = append(targets, downTarget{name: pane.Name, pane: domainname.PaneID(pane.Pane), worker: pane.Worker, stopped: pane.Stopped})
	}
	return targets, hasOtherPane, nil
}

// closeWorkerTab closes the worker's tab when no other pane stands in it. Agent
// may close the tab with its last pane, so it is closed only when it is still
// there.
func (l *PaneOperations) closeWorkerTab(tab rexadapter.Tab, name domainname.Seen, dry bool, plan staffing.Down) (bool, error) {
	if dry {
		l.report(staffing.ClosingWorkerTabNotice(name, dry))
		return true, nil
	}
	still, err := l.driver.Tabs()
	if err != nil {
		return false, err
	}
	if !hasTabID(still, tab.ID) {
		return true, nil
	}
	closeTab := l.driver.CloseTab
	if plan.Valid() {
		closeTab = func(id string) error { return l.driver.CloseWorkerDownTab(id, plan) }
	}
	if err := closeTab(tab.ID); err != nil {
		return false, err
	}
	l.report(staffing.ClosingWorkerTabNotice(name, dry))
	return true, nil
}

// tabOf finds one tab by the label it carries.
func tabOf(tabs []rexadapter.Tab, label domainname.Seen) (rexadapter.Tab, bool) {
	for _, tab := range tabs {
		if tab.Label == label {
			return tab, true
		}
	}
	return rexadapter.Tab{}, false
}

// hasTabID reports whether a tab is still there after the panes in it closed.
func hasTabID(tabs []rexadapter.Tab, id string) bool {
	for _, tab := range tabs {
		if tab.ID == id {
			return true
		}
	}
	return false
}

// DownReportOrder gives member names priority in close reports, or lists panes
// in observed order for a stopped launch.
type DownReportOrder struct {
	Members     []domainname.Seen
	RosterFirst bool
}

// Down closes the launch's visible owned panes. Report order can give the
// requested members priority and report absent members, or follow pane order
// for a stopped launch. It does not change which panes are eligible to close.
func (l *PaneOperations) Down(order DownReportOrder, self domainname.PaneID, dry bool) (staffing.DownExecution, error) {
	var observed staffing.InstanceDownObservation
	var agents []rexadapter.Agent
	var err error
	if order.RosterFirst {
		agents, err = l.driver.LiveAgents()
		if err != nil {
			return staffing.DownExecution{}, err
		}
		observed.Live = downAgentPlacements(agents)
	}
	observed.PaneTabs, err = l.downTabLabels()
	if err != nil {
		return staffing.DownExecution{}, err
	}
	owned, panes, err := l.driver.DownInventory()
	if err != nil {
		return staffing.DownExecution{}, err
	}
	observed.Hires = make(map[staffing.PaneRef]staffing.HireRef)
	for _, pane := range panes {
		ref := staffing.PaneRef(pane.ID)
		observed.Visible = append(observed.Visible, staffing.DownPlacement{Name: pane.Label, Pane: ref, Tab: pane.TabID})
		if hire, ok := owned.HireForPane(ref); ok {
			observed.Hires[ref] = hire
		}
	}
	if len(panes) != 0 && agents == nil {
		agents, err = l.driver.LiveAgents()
		if err != nil {
			return staffing.DownExecution{}, err
		}
	}
	observed.LiveAtPaneRead = downAgentPlacements(agents)
	plan := staffing.PlanInstanceDown(l.teamInstance, order.Members, observed, staffing.PaneRef(self))
	return l.closeTargets(plan, dry)
}

func (l *PaneOperations) downTabLabels() (map[string]domainname.Seen, error) {
	tabs, err := l.driver.Tabs()
	if err != nil {
		return nil, err
	}
	labels := make(map[string]domainname.Seen, len(tabs))
	for _, tab := range tabs {
		labels[tab.ID] = tab.Label
	}
	return labels, nil
}

func downAgentPlacements(agents []rexadapter.Agent) []staffing.DownPlacement {
	var placements []staffing.DownPlacement
	for _, agent := range agents {
		placements = append(placements, staffing.DownPlacement{Name: agent.Name, Pane: staffing.PaneRef(agent.PaneID), Tab: agent.TabID})
	}
	return placements
}

// closeTargets closes the other panes first, verifies they are gone, then
// closes the caller's pane so errors can be reported before it disappears.
func (l *PaneOperations) closeTargets(plan staffing.InstanceDownPlan, dry bool) (staffing.DownExecution, error) {
	var execution staffing.DownExecution
	for _, member := range plan.Missing {
		l.report(staffing.MissingMemberNotice(member, dry))
	}
	l.stage(progress.Step{Stage: progress.ClosingMembers})
	var deadline time.Time
	for i, phase := range plan.ClosePhases() {
		for _, pane := range phase.Panes {
			target := downTarget{name: pane.Name, pane: domainname.PaneID(pane.Pane), worker: pane.Worker,
				stopped: pane.Stopped, self: phase.ClosingCaller}
			if err := l.closePane(&execution, target, dry); err != nil {
				execution.Outcome = refusedClose(target.pane)
				return execution, err
			}
		}
		if i == 0 {
			deadline = l.now().Add(time.Duration(l.timeout) * time.Millisecond)
		}
		if !dry {
			outcome, err := l.waitDownPanes(deadline, domainname.PaneID(phase.Keep), staffing.Down{}, nil,
				func(panes []staffing.DownPlacement) *staffing.DownTimeout {
					return plan.InstanceTimeout(l.teamInstance, phase.Keep, l.timeout, panes)
				})
			execution.Outcome = outcome
			if err != nil {
				return execution, err
			}
		}
	}
	l.report(execution.InstanceSummary(l.teamInstance, dry, len(plan.Missing)))
	return execution, nil
}

// closePane reports the attempt before closing the pane. Closing the caller
// can stop the process before it returns.
func (l *PaneOperations) closePane(execution *staffing.DownExecution, target downTarget, dry bool) error {
	planned := staffing.PlannedPaneClose{Name: target.name, Pane: staffing.PaneRef(target.pane), Worker: target.worker, Stopped: target.stopped}
	pane := planned.CloseAttempt(l.teamInstance, target.self)
	l.report(pane.Notice(dry))
	var err error
	if !dry {
		err = l.closeAgentPane(target)
	}
	execution.RecordClose(pane, dry, err)
	return err
}

func (l *PaneOperations) closeAgentPane(target downTarget) error {
	var closeFailed func()
	if l.sessions != nil {
		closeFailed = l.sessions.BeforeClose(l.driver, target.name, target.pane, target.worker)
	}
	var err error
	if target.plan.Valid() {
		err = l.driver.CloseWorkerDownPane(target.pane, target.plan)
	} else {
		err = l.driver.ClosePane(target.pane)
	}
	if err != nil && closeFailed != nil {
		closeFailed()
	}
	return err
}

// Failure is the account of a failed operation from what this launcher recorded:
// which member it stopped on, who had started, and what remains for a person to
// put away.
func (l *Launcher) Failure(err error) staffing.StartFailure {
	l.mu.Lock()
	defer l.mu.Unlock()
	failure := staffing.StartFailure{
		Member:  l.failedMember,
		Started: append([]string(nil), l.started...),
		Tab:     l.teamInstance.String(),
		Panes:   len(l.progress.Panes),
		Reason:  err.Error(),
	}
	return failure
}

// ProgressReading reads the operation and any outstanding startup question.
func (l *PaneOperations) ProgressReading() (progress.Reading, *staffing.StartupWait) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.progress.Reading(), l.waiting
}

// preflightIn is the checks every boot makes, in a workspace the caller chose:
// the members' directories, the Rex commands, that no member's name is live,
// and that the workspace is there.
func (l *Launcher) preflightIn(workspace string, members []staffing.MemberStart, paneLabels func() ([]string, error)) error {
	for i := range members {
		if !isDir(members[i].Cwd) {
			return words.Errorf("start.cwd-directory", i18n.English, members[i].Cwd)
		}
	}
	if workspace == "" {
		return i18n.Errorf("error.workspace_missing")
	}
	live, err := paneLabels()
	if err != nil {
		return err
	}
	if conflicts := staffing.ConflictingStartNames(members, live); len(conflicts) > 0 {
		return words.Errorf("start.live-names", i18n.English, strings.Join(conflicts, ", "))
	}
	return nil
}

// createTab makes the new tab whose root pane the first member holds.
func (l *Launcher) createTab(workspace string, first *staffing.MemberStart, label string, hire *staffing.Hire) (domainname.PaneID, error) {
	l.stage(progress.Step{Stage: progress.CreatingTab})
	root, err := l.terminal.OpenTab(workspace, label, first, hire, func(id string) {
		l.mu.Lock()
		l.progress.TabID = id
		l.mu.Unlock()
		if l.sessions != nil {
			l.sessions.Begin(l.starts...)
		}
	})
	if err != nil {
		return "", err
	}
	l.place(first.Name.String(), root)
	l.notify(Event{CreatedTab: label, Workspace: l.workspace})
	return root, nil
}

func (l *Launcher) layOut(step layout.Step) error {
	switch s := step.(type) {
	case layout.Split:
		target, err := l.lookup(s.Target)
		if err != nil {
			return err
		}
		return l.splitPane(l.paneOf(s.Source), target, s.Direction)
	case layout.Rename:
		return l.namePane(s.Member)
	}
	return nil
}

// splitPane splits one pane and gives the new pane to one member.
func (l *Launcher) splitPane(source domainname.PaneID, member *staffing.MemberStart, direction string) error {
	pane, err := l.terminal.SplitMember(source, direction, member)
	if err != nil {
		return err
	}
	l.place(member.Name.String(), pane)
	return nil
}

// namePane names a member's pane after it, so hergy finds the member by the name
// on its pane when its agent is not live.
func (l *Launcher) namePane(member string) error {
	l.mark(member, progress.PaneCreated)
	target, err := l.lookup(member)
	if err != nil {
		return err
	}
	return l.terminal.Rename(l.paneOf(member), target.Name)
}

func (l *Launcher) start(member *staffing.MemberStart, next staffing.StartupContinuation, tabLabel string, preamble i18n.AgentText) error {
	l.stage(progress.Step{Stage: progress.StartingMember, Member: member.Name.String()})
	l.mu.Lock()
	l.failedMember = member.Name.String()
	l.mu.Unlock()
	l.mark(member.Name.String(), progress.StartRequested)
	pane := l.paneOf(member.Name.String())
	reason := sessionlog.StartFailed
	if l.sessions != nil {
		requestedAt := l.sessions.Now()
		l.sessions.Starting(member, pane, requestedAt)
		defer func() { l.sessions.Start(l.driver, member, pane, requestedAt, reason) }()
	}
	if err := l.terminal.Begin(pane, l.timeout); err != nil {
		// A member that asks a human a question while it starts is waited on,
		// not reported: Rex calls it not ready, and the person answers in the
		// pane (d-d589).
		if !rexadapter.Is(err, rexadapter.StartupQuestion) {
			return err
		}
		reason = sessionlog.Undelivered
		if err := l.awaitStartup(member, next, tabLabel); err != nil {
			return err
		}
	}
	reason = sessionlog.Undelivered
	l.mark(member.Name.String(), progress.Ready)
	if err := l.submit(member, member.Name, staffing.PromptInitial, preamble); err != nil {
		return err
	}
	reason = sessionlog.NoReason
	l.mu.Lock()
	l.started = append(l.started, member.Name.String())
	l.mu.Unlock()
	return nil
}

func (l *Launcher) submit(member *staffing.MemberStart, target domainname.Target, operation staffing.PromptOperation, preamble i18n.AgentText) error {
	if l.prompt.Command == "" {
		return errors.New("launcher: prompt submission requires a recording command")
	}
	var body i18n.AgentText
	if operation == staffing.PromptInitial && member.Instructions != nil {
		body = i18n.AgentText(member.Instructions.Startup)
	} else {
		body = l.prompt.render(member)
	}
	label := member.Name.String()
	l.stage(progress.Step{Stage: progress.SubmittingPrompt, Member: label})
	l.promptProgress(label, operation, staffing.ReceiptPending)
	submission, err := l.terminal.SubmitMemberPrompt(target, l.prompt.inputOf(member, operation), preamble+body, l.prompt.Now)
	if submission.SaveErr != nil {
		l.prompt.SaveFailed(submission.SaveErr)
	}
	l.promptProgress(label, operation, submission.Result)
	if submission.Result == staffing.ReceiptUnconfirmed {
		return &Undelivered{Name: label, Pane: l.paneOf(label), Recovery: repromptRetry(l.project.String(), l.teamInstance.String(), label), Cause: err}
	}
	if err != nil {
		return err
	}
	l.report(staffing.MemberPromptSubmitted{Member: label, Pane: staffing.PaneRef(l.paneOf(label))})
	return nil
}

func (l *Launcher) promptProgress(label string, operation staffing.PromptOperation, result staffing.ReceiptResult) {
	l.mu.Lock()
	l.receipts[label] = result
	l.mu.Unlock()
	switch result {
	case staffing.ReceiptPending:
		l.mark(label, progress.PromptRequested)
	case staffing.ReceiptConfirmed:
		if operation == staffing.PromptInitial {
			l.mark(label, progress.StartupPromptReceived)
		} else {
			l.mark(label, progress.PromptResent)
		}
	case staffing.ReceiptUnconfirmed:
		l.mark(label, progress.PromptUndelivered)
	case staffing.ReceiptRefused:
		// A refusal leaves progress at the request and is reported by the error.
	}
}

func (l *PaneOperations) stage(stage progress.Step) {
	l.mu.Lock()
	l.progress.At(stage)
	l.mu.Unlock()
	l.notify(Event{Stage: stage, Workspace: l.workspace})
}

func (l *PaneOperations) mark(name string, state progress.MemberState) {
	l.mu.Lock()
	l.progress.Mark(name, state)
	l.mu.Unlock()
	l.notify(Event{Member: name, State: state, Workspace: l.workspace})
}

func (l *PaneOperations) place(name string, pane domainname.PaneID) {
	l.mu.Lock()
	l.progress.Place(name, pane)
	l.mu.Unlock()
	l.notify(Event{Member: name, Pane: pane, Workspace: l.workspace})
}

// waitingAt tells the observer where a person answers a startup question, and
// that the wait is over when member is nil (d-d589).
func (l *Launcher) waitingAt(member *staffing.MemberStart, tabLabel, tabID string) {
	if l.observe == nil {
		return
	}
	if member == nil {
		l.observe(Event{Workspace: l.workspace})
		return
	}
	l.observe(Event{
		Stage:     progress.Step{Stage: progress.AwaitingAnswer, Member: member.Name.String()},
		Member:    member.Name.String(),
		Pane:      l.paneOf(member.Name.String()),
		TabID:     tabID,
		Workspace: l.workspace,
		Waiting: &Waiting{
			Member: member.Name.String(), Agent: member.Name.String(),
			// The pane is named as a person reads it on the screen, not Rex's
			// pane id: the row the question stands on names the same place the
			// activity screen does (r-5b96 audit 9).
			Workspace: l.wsLabel, Tab: tabLabel, Pane: member.Name.String(),
		},
	})
}

func (l *PaneOperations) report(report staffing.OperationReport) {
	if l.observe != nil {
		l.observe(Event{Report: report})
	}
}

// notify hands one step to the observer, when there is one.
func (l *PaneOperations) notify(event Event) {
	if l.observe == nil {
		return
	}
	event.TabID = l.tabID()
	l.observe(event)
}

// sleeping waits one step of a watch. A cancelled launcher stops at once with
// ErrCancelled instead of waiting for the member.
func (l *PaneOperations) sleeping(step time.Duration) error {
	if l.ctx == nil {
		l.pause(step)
		return nil
	}
	select {
	case <-l.ctx.Done():
		return ErrCancelled
	case <-time.After(step):
		return nil
	}
}

func (l *PaneOperations) paneOf(name string) domainname.PaneID {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.progress.Panes[name]
}

func (l *PaneOperations) tabID() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.progress.TabID
}

func namesOf(members []staffing.MemberStart) []string {
	names := make([]string, len(members))
	for i, member := range members {
		names[i] = member.Name.String()
	}
	return names
}

// lookup finds one member as a start: by its agent name first, then by its short
// name, so both the internal lookups (which use the agent name) and the
// command-line member names (the short member name) resolve.
func (l *PaneOperations) lookup(name string) (*staffing.MemberStart, error) {
	for i := range l.starts {
		if l.starts[i].Name.String() == name || l.starts[i].Short.String() == name {
			return &l.starts[i], nil
		}
	}
	return nil, i18n.Errorf("error.no_member", name)
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
