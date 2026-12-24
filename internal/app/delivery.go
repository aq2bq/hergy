package app

import (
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
	Team    RunningTeam
	Start   staffing.MemberStart
	State   string
	Plan    staffing.Plan
	Changes []Change
	WhyNot  string
	Rule    words.RuleID
}

// CanApply says whether hergy may apply the drift to this member now: a member
// with no drift of its own is not in the plan, a start needs no waiting, and a
// send or a restart needs a member that is not working (d-aacf).
func (m PlannedMember) CanApply() bool {
	return m.Plan.Action().CanApply()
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
func planTeam(one *DeliveryPlan, running RunningTeam, judged activity.Team, byAgent map[string]activity.Node, readiness map[string]staffing.MemberReadiness, compare func(RunningTeam) map[string]staffing.ApplyComparison) {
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
	launch := running.state.Staffing()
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
		state := "absent"
		if live {
			state = node.State.Slug()
		}
		choice := launch.PlanApply(label, comparison[label], live, readiness[label])
		changes := display.RenderDeliveryChanges(choice.Changes(), false)
		planned := plannedMember(running, start, state, start.Short.String(), changes, choice)
		one.Members[label] = planned
		oldRecord = oldRecord || choice.HasLegacyReceipt()
		for _, purpose := range choice.ChangedWorkerProfiles() {
			addNote(display.ApplyWorkerNote(purpose))
		}
		if choice.Changed() {
			row.Members = append(row.Members, applyMemberReading(planned, label, start.Short.String()))
		}
	}
	for _, purpose := range launch.ChangedWorkerProfiles(workerProfiles(running.Built)) {
		addNote(display.ApplyWorkerNote(purpose))
	}

	if oldRecord {
		// Without a known process fingerprint a changed profile cannot be
		// distinguished from the one still running.
		addNote(display.ApplyLegacyNote())
	}
	// Activity reports members outside the new definition alongside hired workers.
	for _, hired := range judged.Hired {
		label := hired.Agent.String()
		choice := launch.PlanApply(label, staffing.ApplyComparison{}, true, readiness[label])
		if !choice.Changed() {
			continue
		}
		short := domainname.ShortIn(hired.Agent, running.Name.Observation()).String()
		planned := plannedMember(running, staffing.MemberStart{}, hired.State.Slug(), short, nil, choice)
		one.Members[label] = planned
		row.Members = append(row.Members, applyMemberReading(planned, label, short))
	}
	if len(row.Members) > 0 {
		one.Apply.Teams = append(one.Apply.Teams, row)
		one.Apply.Count += len(row.Members)
	}
}

func plannedMember(team RunningTeam, start staffing.MemberStart, state, short string, changes []Change, choice staffing.Plan) PlannedMember {
	member := PlannedMember{
		Team: team, Start: start, State: state,
		Plan: choice, Changes: changes,
	}
	if !member.CanApply() {
		member.Rule = display.ApplyBlockRule(choice.ApplyBlock())
		member.WhyNot = words.Errorf(member.Rule, i18n.English, short).Error()
	}
	return member
}

func applyMemberReading(planned PlannedMember, label, short string) ApplyMember {
	changes := planned.Changes
	if changes == nil {
		changes = []Change{}
	}
	return ApplyMember{
		Name: label, Short: short, Role: planned.Start.Role,
		State: planned.State, How: planned.Plan.Action(), Changes: changes,
		CanApply: planned.CanApply(), ConversationLost: planned.Plan.ConversationLost(),
		Rule: planned.Rule, WhyNot: planned.WhyNot,
	}
}

// compareDelivery reads settings and receipts without consulting live status.
func compareDelivery(running RunningTeam, cat *catalog.Catalog) map[string]staffing.ApplyComparison {
	launch := running.state.Staffing()
	out := make(map[string]staffing.ApplyComparison, len(running.Built.Starts))
	for _, start := range running.Built.Starts {
		label := start.Name.String()
		out[label] = launch.CompareApply(staffing.ApplySettings{
			Name: label, Start: staffingfile.StartFingerprint(start.Kind.String(), start.Args),
			Env: staffingfile.EnvFingerprint(start.Env),
		}, func(command, language string) (*staffing.RebuiltPrompt, error) {
			return rebuildDeliveryPrompt(cat, running, start, command, language)
		}, readLegacyPromptRule)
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

// rebuildDeliveryPrompt builds the current settings with the receipt's executable
// and language and the running team's own project.
func rebuildDeliveryPrompt(cat *catalog.Catalog, running RunningTeam, start staffing.MemberStart, command, language string) (*staffing.RebuiltPrompt, error) {
	node, ok := running.Built.Team.Definition.Graph.Member(start.Short.String())
	if !ok {
		return nil, nil
	}
	if command == "" {
		command = executable()
	}
	run := prompt.Run{
		Team: domainname.RunningNames(running.Built.Team.Name), Executable: command, Base: running.Project, Lang: language,
		Reader: cat.Reader(), Sources: cat, Display: cat.Display,
	}
	built, err := prompt.Member(running.Built.Team.Definition, &node, run)
	if err != nil {
		return nil, err
	}
	start.Prompt, start.Segments = built.Text, built.Segments
	start.RoleDoc, start.HasRole, start.Read = built.Role, built.HasRole, built.Read
	return &staffing.RebuiltPrompt{Member: start, Documents: deliveryDocs(cat, built.Documents)}, nil
}

// readLegacyPromptRule passes Settings' YAML conversion to the receipt comparison.
func readLegacyPromptRule(text, path string) (string, error) {
	document, err := migrate.Convert(text, path)
	return document.Text, err
}

// deliveryDocs projects the captured rule contents for comparison and display.
func deliveryDocs(cat *catalog.Catalog, documents []document.ReadDocument) []staffing.PromptDocument {
	var out []staffing.PromptDocument
	for _, doc := range documents {
		out = append(out, staffing.PromptDocument{Path: doc.Doc.Path, Display: cat.Display(doc.Doc.Path), Text: doc.Text})
	}
	return out
}

// deliveryInput is the current snapshot and the visible project catalogs.
type deliveryInput struct {
	Views   []ProjectView
	Session session
	build   teamBuild
	compare func(RunningTeam) map[string]staffing.ApplyComparison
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
		compare = func(running RunningTeam) map[string]staffing.ApplyComparison {
			return compareDelivery(running, running.Catalog)
		}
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
