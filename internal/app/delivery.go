package app

import (
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/settings/migrate"

	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/domain/document"

	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter"

	domainname "github.com/aq2bq/hergy/internal/domain/name"

	"github.com/aq2bq/hergy/internal/activity"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/settings/prompt"
	"github.com/aq2bq/hergy/internal/staffing/promptdiff"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/words"
)

// DeliveryPlan is one reading of the running Members: the drift the apply sheet
// reads, and every live member the request may name, whether it changed or not,
// so the API can tell "nothing to apply" from "not running".
type DeliveryPlan struct {
	Apply   ApplyList
	Members map[string]PlannedMember
}

// PlannedMember binds a member to its run, drift and execution choice.
type PlannedMember struct {
	Team             RunningTeam
	Start            staffing.MemberStart
	State            string
	Changed          bool
	ConversationLost bool
	Changes          []Change
	How              staffing.Action
	WhyNot           string
	Rule             words.RuleID
}

// CanApply says whether hergy may apply the drift to this member now: a member
// with no drift of its own is not in the plan, a start needs no waiting, and a
// send or a restart needs a member that is not working (d-aacf).
func (m PlannedMember) CanApply() bool {
	return m.How.CanApply()
}

// byAgentOf is the judged members by the name Rex knows them by: the members
// an agent is live for.
func byAgentOf(judged activity.Team) map[string]activity.Node {
	out := map[string]activity.Node{}
	for _, node := range judged.Nodes {
		if node.Agent.String() != "" {
			out[node.Agent.String()] = node
		}
	}
	return out
}

// planTeam adds one running team's drift to the plan: the members whose prompt,
// start or env differs, the members the definition has and no agent is live for,
// and the members the definition no longer has.
func planTeam(one *DeliveryPlan, running RunningTeam, judged activity.Team, byAgent map[string]activity.Node, readiness map[string]staffing.MemberReadiness, compare func(RunningTeam) deliveryDrift) {
	row := ApplyTeam{
		Team: running.Name.String(), Definition: running.Definition,
		Project: running.Project, ProjectName: running.ProjectName,
		Notes: []string{}, Members: []ApplyMember{},
	}
	if running.Built == nil {
		// A definition that does not build has no member to Apply: the row says
		// why in the words hergy status uses (2.2). The row is here only when
		// an agent of the team is live, because otherwise there is no drift a
		// person can act on.
		if len(judged.Nodes) > 0 || len(judged.Hired) > 0 {
			row.Error = running.Broken
			one.Apply.Teams = append(one.Apply.Teams, row)
		}
		return
	}
	comparison := compare(running)
	recorded := comparison.receipts
	oldRecord := false
	noted := map[string]bool{}
	addNote := func(text string) {
		if text == "" || noted[text] {
			return
		}
		noted[text] = true
		row.Notes = append(row.Notes, text)
	}
	for _, start := range running.Built.Starts {
		label := start.Name.String()
		node, live := byAgent[label]
		record, hasRecord := recorded[label]
		drift := comparison.members[label]
		state := "absent"
		shownChanges := []Change{}
		if live {
			state = node.State.Slug()
			oldRecord = oldRecord || (hasRecord && !record.KnowsStart())
			drift.Changes = slices.Clone(drift.Changes)
			shownChanges = drift.Changes
		} else {
			drift = memberDrift{}
		}
		choice := staffing.PlanApply(staffing.ApplySituation{
			Defined: true, Live: live, HasReceipt: hasRecord, Readiness: readiness[label],
			PromptChanged: drift.prompt, StartChanged: drift.Start, EnvironmentChanged: drift.env,
		})
		planned := plannedMember(running, start, state, start.Short.String(), drift.Changes, choice)
		one.Members[label] = planned
		for _, change := range drift.Changes {
			if change.Kind == staffing.WorkerProfileChanged {
				addNote(i18n.Tf("apply.note_worker", change.Worker))
			}
		}
		if planned.Changed {
			row.Members = append(row.Members, applyMemberReading(planned, label, start.Short.String(), shownChanges))
		}
	}
	for _, purpose := range running.state.Staffing().ChangedWorkerProfiles(workerProfiles(running.Built)) {
		addNote(i18n.Tf("apply.note_worker", purpose))
	}

	if oldRecord {
		// Without a known process fingerprint a changed profile cannot be
		// distinguished from the one still running.
		addNote(i18n.T("apply.note_old_record"))
	}
	// Activity reports members outside the new definition alongside hired workers.
	for _, hired := range judged.Hired {
		label := hired.Agent.String()
		_, hasReceipt := recorded[label]
		choice := staffing.PlanApply(staffing.ApplySituation{Live: true, HasReceipt: hasReceipt})
		if !choice.Changed() {
			continue
		}
		short := domainname.ShortIn(hired.Agent, running.Name.Observation()).String()
		planned := plannedMember(running, staffing.MemberStart{}, hired.State.Slug(), short, nil, choice)
		one.Members[label] = planned
		row.Members = append(row.Members, applyMemberReading(planned, label, short, []Change{}))
	}
	if len(row.Members) > 0 {
		one.Apply.Teams = append(one.Apply.Teams, row)
		one.Apply.Count += len(row.Members)
	}
}

func plannedMember(team RunningTeam, start staffing.MemberStart, state, short string, changes []Change, choice staffing.Plan) PlannedMember {
	member := PlannedMember{
		Team: team, Start: start, State: state,
		Changed: choice.Changed(), Changes: changes,
		How: choice.Action(), ConversationLost: choice.ConversationLost(),
	}
	if !member.CanApply() {
		member.Rule = display.ApplyBlockRule(choice.ApplyBlock())
		member.WhyNot = words.Errorf(member.Rule, i18n.English, short).Error()
	}
	return member
}

func applyMemberReading(planned PlannedMember, label, short string, changes []Change) ApplyMember {
	return ApplyMember{
		Name: label, Short: short, Role: planned.Start.Role,
		State: planned.State, How: planned.How, Changes: changes,
		CanApply: planned.CanApply(), ConversationLost: planned.ConversationLost,
		Rule: planned.Rule, WhyNot: planned.WhyNot,
	}
}

type deliveryDrift struct {
	receipts map[string]staffing.Receipt
	members  map[string]memberDrift
}

// compareDelivery reads the received and current settings without consulting live status.
func compareDelivery(running RunningTeam, cat *catalog.Catalog) deliveryDrift {
	receipts := map[string]staffing.Receipt{}
	if launch := running.state.Staffing(); launch != nil {
		for _, receipt := range launch.ReceivedPrompts() {
			receipts[receipt.Name] = receipt
		}
	}
	out := deliveryDrift{receipts: receipts, members: make(map[string]memberDrift, len(receipts))}
	for _, start := range running.Built.Starts {
		if receipt, ok := receipts[start.Name.String()]; ok {
			out.members[start.Name.String()] = readMemberDrift(cat, running, start, receipt, true)
		}
	}
	return out
}

// workerProfiles prepares the Settings values for the launch's comparison.
func workerProfiles(r *Resolved) []staffing.WorkerProfileReading {
	var out []staffing.WorkerProfileReading
	for _, worker := range r.Team.Definition.Graph.Workers {
		profile, ok := r.Profiles[worker.Profile]
		if !ok {
			continue
		}
		out = append(out, staffing.WorkerProfileReading{
			From: worker.From, Purpose: worker.Purpose.String(), Profile: worker.Profile,
			Start: staffingfile.StartFingerprint(profile.Kind, profile.Args),
			Env:   staffingfile.EnvFingerprint(profile.Env),
		})
	}
	return out
}

// memberDrift is what one live member differs in: its prompt, how it is started,
// and its environment. The start and the env come from the fingerprints the
// running state keeps, so a changed profile is told from a changed prompt; a
// receipt without known fingerprints leaves both false.
type memberDrift struct {
	prompt  bool
	Start   bool
	env     bool
	Changes []Change
}

// memberDrift reads one live member's drift: the prompt comparison, and the
// fingerprints the running state keeps of the start and the env.
func readMemberDrift(cat *catalog.Catalog, running RunningTeam, start staffing.MemberStart, recorded staffing.Receipt, hasRecord bool) memberDrift {
	var drift memberDrift
	drift.prompt, drift.Changes = memberChanges(cat, running, start, recorded, hasRecord)

	if hasRecord {
		drift.Start, drift.env = recorded.ChangedStart(
			staffingfile.StartFingerprint(start.Kind.String(), start.Args), staffingfile.EnvFingerprint(start.Env))
	}
	if drift.Start {
		drift.Changes = append(drift.Changes, Change{Kind: staffing.StartChanged, Text: i18n.T("apply.start_changed")})
	}
	if drift.env {
		drift.Changes = append(drift.Changes, Change{Kind: staffing.EnvironmentChanged, Text: i18n.T("apply.env_changed")})
	}
	return drift
}

// memberChanges says whether the prompt this member last read differs from the
// prompt its current definition builds, and what changed. The old prompt and
// documents come from the running state; the current prompt is built with the
// facts recorded at that receipt, so the comparison is about the definition, not
// about which hergy or project is reading it now.
func memberChanges(cat *catalog.Catalog, running RunningTeam, start staffing.MemberStart, recorded staffing.Receipt, hasRecord bool) (bool, []Change) {
	if !hasRecord {
		return false, nil
	}
	old := recorded.Prompt
	node, ok := running.Built.Team.Definition.Graph.Member(start.Short.String())
	if !ok {
		return false, nil
	}
	run := prompt.Run{
		Team: domainname.RunningNames(running.Built.Team.Name), Executable: recorded.Executable, Base: running.Project, Lang: recorded.Lang,
		Reader: cat.Reader(), Sources: cat, Display: cat.Display,
	}
	if run.Executable == "" {
		run.Executable = executable()
	}
	if run.Base.IsZero() {
		// The team's own project, not the one serve was started in: a team of
		// another listed project is built from that project (r-2e49).
		run.Base = running.Project
	}
	built, err := prompt.Member(running.Built.Team.Definition, &node, run)
	if err != nil {
		return true, []Change{{Kind: staffing.PromptChanged, Text: i18n.T("delivery.prompt_changed"), Handed: i18n.Handed("delivery.prompt_changed")}}
	}
	if string(old) == built.Text {
		return false, nil
	}
	current := start
	current.Prompt, current.Segments = built.Text, built.Segments
	current.RoleDoc, current.HasRole, current.Read = built.Role, built.HasRole, built.Read
	changes := readChanges(promptdiff.Compare(running.Built.ModelTeamName(), recorded, current, deliveryDocs(cat, built.Documents), readLegacyPromptRule))
	if len(changes) == 0 {
		changes = []Change{{Kind: staffing.PromptChanged, Text: i18n.T("delivery.prompt_changed"), Handed: i18n.Handed("delivery.prompt_changed")}}
	}
	return true, changes
}

// readLegacyPromptRule passes Settings' YAML conversion to the receipt comparison.
func readLegacyPromptRule(text, path string) (string, error) {
	document, err := migrate.Convert(text, path)
	return document.Text, err
}

// deliveryDocs projects the captured rule contents for comparison and display.
func deliveryDocs(cat *catalog.Catalog, documents []document.ReadDocument) []promptdiff.Doc {
	var out []promptdiff.Doc
	for _, doc := range documents {
		out = append(out, promptdiff.Doc{Path: doc.Doc.Path, Display: cat.Display(doc.Doc.Path), Text: doc.Text})
	}
	return out
}

// deliveryInput is the current snapshot and the visible project catalogs.
type deliveryInput struct {
	Views   []ProjectView
	Session session
	build   teamBuild
	compare func(RunningTeam) deliveryDrift
	Now     time.Time
}

// computeDelivery calculates drift without depending on a web DTO.
func computeDelivery(in deliveryInput) DeliveryPlan {
	one := DeliveryPlan{Apply: ApplyList{Teams: []ApplyTeam{}, Rex: ReadNote{OK: true}}, Members: map[string]PlannedMember{}}
	if in.Session.Err != nil {
		one.Apply.Rex = ReadNote{Text: in.Session.Err.Error()}
		return one
	}
	build := in.build
	if build == nil {
		build = buildTeam
	}
	compare := in.compare
	if compare == nil {
		compare = func(running RunningTeam) deliveryDrift { return compareDelivery(running, running.Catalog) }
	}
	for _, running := range buildRunningTeams(in.Views, in.Session, build) {
		read := in.Session.forRun(running.state)
		judged := judgeOf(running, read, in.Now)
		readiness := make(map[string]staffing.MemberReadiness, len(read.Agents))
		for _, agent := range agentsOf(read, running.Name) {
			readiness[agent.Agent.String()] = rexadapter.MemberReadiness(rexclient.ParseStatus(agent.Status))
		}
		planTeam(&one, running, judged.Team, byAgentOf(judged.Team), readiness, compare)
	}
	return one
}
