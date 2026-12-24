package app

import (
	"context"
	"errors"
	"strings"
	"time"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/settings/environment"

	"github.com/aq2bq/hergy/internal/staffing"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	target "github.com/aq2bq/hergy/internal/selection"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/launcher"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	"github.com/aq2bq/hergy/internal/staffing/statefile/launchlog"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnrex "github.com/aq2bq/hergy/internal/turntaking/rexadapter"
	"github.com/aq2bq/hergy/internal/words"
)

// MemberInput is an unresolved CLI member selection with an execution policy.
type MemberInput struct {
	Env         environment.Env
	Team        target.Input
	Member      string
	All, Dry    bool
	Timeout     int
	RequirePane bool
	Observe     func(Event)
	Now         func() time.Time
	Pause       func(time.Duration) // Optional stop wait, paired with Now.
}

// MemberResult carries a dry plan or the next action after interruption.
type MemberResult struct {
	Plan *Plan
	Next string
}

func resolveMember(in MemberInput, dryRead bool) (*Resolved, error) {
	cat := in.Env.Catalog(source.Disk{})
	if dryRead {
		return resolveTeamDry(cat, in.Env.ProjectRoot, in.Team)
	}
	read := discoverSession(context.Background(), in.Team.String())
	return resolveObservedMember(in, read)
}

func resolveObservedMember(in MemberInput, read session) (*Resolved, error) {
	if read.Err != nil {
		return nil, read.Err
	}
	names := make([]domainname.TeamRef, len(read.Runs))
	for i, one := range read.Runs {
		names[i] = one.Team
	}
	selected, err := in.Team.ResolveTeam(names, currentTeamHint(read))
	if err != nil {
		return nil, err
	}
	one, _ := staffingrex.FindRunning(read.Runs, selected.String())
	return buildRunning(in.Env.Catalog(source.Disk{}), in.Env.ProjectRoot, one)
}

func memberPlan(in MemberInput, mode string, dryRead bool) (*Plan, error) {
	cat := in.Env.Catalog(source.Disk{})
	if err := sharedAgreementStops(cat); err != nil {
		return nil, err
	}
	r, err := resolveMember(in, dryRead)
	if err != nil {
		return nil, err
	}
	return selectMemberPlan(in, r, mode)
}

func selectMemberPlan(in MemberInput, r *Resolved, mode string) (*Plan, error) {
	member := in.Member
	if in.All {
		member = ""
	}
	selected, err := r.SelectStarts(member)
	if err != nil {
		return nil, err
	}
	return &Plan{Resolved: r, Members: selected, Mode: mode}, nil
}

func requireMemberPane(in MemberInput) error {
	if in.RequirePane && CurrentPane() == "" {
		return words.Errorf("runtime.managed-pane", i18n.English)
	}
	return nil
}

// Refresh restarts existing members, preserving the no-new-pane rule.
func Refresh(ctx context.Context, in MemberInput) (MemberResult, error) {
	if err := sharedAgreementStops(in.Env.Catalog(source.Disk{})); err != nil {
		return MemberResult{}, err
	}
	read := readLocatedSession(ctx, in.Team.String())
	r, err := resolveObservedMember(in, read)
	if err != nil {
		return MemberResult{}, err
	}
	plan, err := selectMemberPlan(in, r, "restart")
	out := MemberResult{Plan: plan}
	if err != nil {
		return out, err
	}
	inventory := read.ByTeam[r.Team.Name.String()]
	for _, member := range plan.Members {
		if err := inventory.refuseMovedPane(member.Name.String()); err != nil {
			return out, err
		}
	}
	probe, err := operationLauncher(ctx, r, in.Timeout, in.Observe)
	if err != nil {
		return out, err
	}
	newPanes, err := probe.RefreshDry(plan.Members, CurrentPane())
	if err != nil {
		return out, err
	}
	if len(newPanes.Members) > 0 {
		var names []string
		for _, name := range newPanes.Members {
			names = append(names, domainname.ShortIn(name.Observation(), r.Team.Name.Observation()).String())
		}
		return out, words.Errorf("refresh.no-pane", i18n.English, strings.Join(names, i18n.T("list.separator")))
	}
	member := in.Member
	if in.All {
		member = "--all"
	}
	plan.Next = "refresh " + member + " --team " + r.Team.Name.String()
	if in.Dry {
		return out, nil
	}
	if err := requireMemberPane(in); err != nil {
		return out, err
	}
	emit(in.Observe, Event{Plan: plan})
	l, err := operationLauncher(ctx, r, in.Timeout, in.Observe)
	if err != nil {
		return out, err
	}
	l.WithSessions(startSessionRecorder(r, in.Now, in.Observe))
	var warnings recordingWarnings
	defer warnings.emit(in.Observe)
	configurePromptRecording(l, launchlog.CommandRefresh, in.Now, &warnings)
	err = execute(ctx, l, in.Observe, nil, func() error { return l.Refresh(plan.Members, CurrentPane()) })
	if ctx.Err() == nil && (err == nil || launcher.IsUndelivered(err)) {
		warnings.launchFailed(recordReceivedLaunch(in.Env, r, launchlog.CommandRefresh, plan.Members, l, launchlog.Workspace{}))
	}
	return out, err
}

// Reprompt sends current bootstrap prompts without replacing conversations.
func Reprompt(ctx context.Context, in MemberInput) (MemberResult, error) {
	plan, err := memberPlan(in, "reprompt", in.Dry)
	out := MemberResult{Plan: plan}
	if err != nil {
		return out, err
	}
	r := plan.Resolved
	member := in.Member
	if in.All {
		member = "--all"
	}
	plan.Next = "reprompt " + member + " --team " + r.Team.Name.String()
	if in.Dry {
		return out, nil
	}
	if err := requireMemberPane(in); err != nil {
		return out, err
	}
	emit(in.Observe, Event{Plan: plan})
	l, err := operationLauncher(ctx, r, in.Timeout, in.Observe)
	if err != nil {
		return out, err
	}
	var warnings recordingWarnings
	defer warnings.emit(in.Observe)
	configurePromptRecording(l, launchlog.CommandReprompt, in.Now, &warnings)
	preambles := resendPreambles(in.Env.Catalog(source.Disk{}), in.Env.ProjectRoot, r, plan.Members)
	err = execute(ctx, l, in.Observe, nil, func() error { return l.Reprompt(plan.Members, preambles) })
	if ctx.Err() == nil && (err == nil || launcher.IsUndelivered(err)) {
		warnings.launchFailed(recordReceivedLaunch(in.Env, r, launchlog.CommandReprompt, plan.Members, l, launchlog.Workspace{}))
	}
	return out, err
}

// HireInput keeps unresolved hire words apart from the checked worker start.
type HireInput struct {
	MemberInput
	Name, Purpose, Task, From string
}

// Hire validates a permitted worker, starts it and records its hiring member.
func Hire(ctx context.Context, in HireInput) (MemberResult, error) {
	var out MemberResult
	if err := sharedAgreementStops(in.Env.Catalog(source.Disk{})); err != nil {
		return out, err
	}
	r, err := resolveMember(in.MemberInput, in.Dry)
	if err != nil {
		return out, err
	}
	worker, err := launcher.PrepareHire(r.ModelTeamName(), r.Starts, r.Profiles, in.Name, in.Purpose, in.Task, in.From)
	if err != nil {
		return out, err
	}
	wireStart(worker, r.Team.Name.String())
	for _, note := range display.SignalNotes([]staffing.MemberStart{*worker}) {
		emit(in.Observe, Event{Text: note})
	}
	out.Plan = &Plan{Resolved: r, Members: []staffing.MemberStart{*worker}, Mode: "spawn"}
	if in.Dry {
		return out, nil
	}
	if err := requireMemberPane(in.MemberInput); err != nil {
		return out, err
	}
	emit(in.Observe, Event{Plan: out.Plan})
	l, err := operationLauncher(ctx, r, in.Timeout, in.Observe)
	if err != nil {
		return out, err
	}
	l.WithSessions(startSessionRecorder(r, in.Now, in.Observe))
	var warnings recordingWarnings
	defer warnings.emit(in.Observe)
	configurePromptRecording(l, "hire", in.Now, &warnings)
	err = execute(ctx, l, in.Observe, nil, func() error {
		return l.Hire(worker, in.Task, func() time.Time { return operationTime(in.Now) })
	})
	return out, err
}

// Nudge sends a short message to one stopped member, with its resolved sender.
func Nudge(ctx context.Context, in MemberInput, body string) error {
	r, err := resolveMember(in, in.Dry)
	if err != nil {
		return err
	}
	member, err := r.Member(in.Member)
	if err != nil {
		return err
	}
	plan := (turntaking.NudgeRequest{Body: body, Caller: staffing.PaneRef(CurrentPane()), Dry: in.Dry}).Message()
	message := i18n.AgentText(plan.Body)
	if plan.UseDefault {
		message = i18n.Handed("nudge.default")
	}
	var from string
	if plan.SenderPane != "" {
		crew := make([]string, 0, len(r.Starts))
		for _, start := range r.Starts {
			crew = append(crew, start.Name.String())
		}
		from = plan.Sender(observeCaller(ctx, r, domainname.PaneID(plan.SenderPane)).String(), crew)
	}
	text := sendText(from, message)
	if in.Dry {
		emit(in.Observe, Event{Text: i18n.Tf("send.dry", member.Name.String(), text)})
		return nil
	}
	driver, err := operationDriver(ctx, r)
	if err != nil {
		return err
	}
	emit(in.Observe, Event{Text: pluginNote()})
	return turnrex.Nudge(driver, member.Name, text, eventWriter{in.Observe})
}

// StopMember interrupts a turn while retaining its conversation and turn record.
func StopMember(ctx context.Context, in MemberInput) (MemberResult, error) {
	var out MemberResult
	r, err := resolveMember(in, in.Dry)
	if err != nil {
		return out, err
	}
	member, err := r.Member(in.Member)
	if err != nil {
		return out, err
	}
	if in.Dry {
		emit(in.Observe, Event{Text: i18n.Tf("stop.dry", member.Name.String())})
		return out, nil
	}
	driver, err := operationDriver(ctx, r)
	if err != nil {
		return out, err
	}
	emit(in.Observe, Event{Text: pluginNote()})
	now, pause := time.Now, time.Sleep
	if in.Pause != nil {
		pause = in.Pause
		if in.Now != nil {
			now = in.Now
		}
	}
	action, err := turnrex.Stop(driver, member.Name, CurrentPane(), eventWriter{in.Observe}, now, pause)
	if action.FollowUpRefresh() {
		out.Next = "refresh " + member.Name.String() + " --team " + r.Team.Name.String()
	}
	return out, err
}

// FocusPolicy preserves the configured CLI selection and the live screen selection.
type FocusPolicy uint8

// Focus selection policies.
const (
	FocusConfigured FocusPolicy = iota
	FocusLive
)

// FocusInput identifies the focus request and its membership policy.
type FocusInput struct {
	MemberInput
	Policy   FocusPolicy
	TeamName string
	Views    []ProjectView
}

// Focus revalidates membership under the chosen entry-point policy.
func Focus(ctx context.Context, input FocusInput) error {
	in := input.MemberInput
	if input.Policy == FocusLive {
		return focusLive(ctx, input)
	}
	r, err := resolveMember(in, false)
	if err != nil {
		return err
	}
	member, err := r.Member(in.Member)
	if err != nil {
		return err
	}
	l, err := operationLauncher(ctx, r, in.Timeout, in.Observe)
	if err != nil {
		return err
	}
	return l.Focus(member)
}

// sendText formats the common sender prefix, including messages sent by tell.
func sendText(from string, body i18n.AgentText) i18n.AgentText {
	sender := i18n.AgentText(from)
	if sender == "" {
		sender = i18n.Handed("send.who_human")
	}
	return i18n.Handedf("send.from", sender) + " " + body
}

// observeCaller reads the agent reported for the caller pane.
func observeCaller(ctx context.Context, r *Resolved, pane domainname.PaneID) domainname.Seen {
	if pane == "" {
		return domainname.Seen{}
	}
	bound, err := operationDriver(ctx, r)
	if err != nil {
		return domainname.Seen{}
	}
	agent, err := bound.Lookup(pane)
	if err != nil {
		return domainname.Seen{}
	}
	return agent.Name
}

func focusLive(ctx context.Context, in FocusInput) error {
	read := readNamedSession(ctx, in.TeamName)
	if read.Err != nil {
		return refuse("unavailable", errors.New(i18n.T("web.activity.rex_unavailable")))
	}
	run, found := staffingrex.FindRunning(read.Runs, in.TeamName)
	if found {
		inventory := read.forRun(run.State)
		for _, one := range readRunningTeamsIn(in.Views, session{Runs: []staffingrex.Running{run}}, false) {
			target, ok := judgeOf(one, inventory, time.Now()).Responses.Focus(in.Member)
			if !ok {
				continue
			}
			bound, err := rexdriver.OpenLaunch(ctx, run.State.Staffing())
			if err != nil || bound.Focus(domainname.Observe(target.Agent)) != nil {
				return refuse("internal", i18n.Errorf("web.activity.focus_failed", "Rex", "Rex"))
			}
			return nil
		}
	}
	return refuse("notfound", errors.New(i18n.T("web.activity.member_not_running")))
}
