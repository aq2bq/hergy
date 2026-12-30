package app

import (
	"context"
	"time"

	"github.com/aq2bq/hergy/internal/settings/migrate"

	harness "github.com/aq2bq/hergy/internal/agentcli"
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
	Instance RunningInstance
	Start    staffing.MemberStart
	State    string
	Plan     staffing.Plan
	Changes  []Change
	WhyNot   string
	Rule     words.RuleID
}

// CanApply says whether hergy may apply the drift to this member now: a member
// with no drift of its own is not in the plan, a start needs no waiting, and a
// send or a restart needs a member that is not working (d-aacf).
func (m PlannedMember) CanApply() bool {
	return m.Plan.Action().CanApply()
}

// byAgentOf is the judged members by the name Rex knows them by: the members
// an agent is live for.
func byAgentOf(judged activity.Instance) map[string]activity.Node {
	out := map[string]activity.Node{}
	for _, node := range judged.Nodes {
		if node.Agent.String() != "" {
			out[node.Agent.String()] = node
		}
	}
	return out
}

// planInstance adds one running team instance's drift to the plan: the members whose prompt,
// start or env differs, the members the template has and no agent is live for,
// and the members the template no longer has.
func planInstance(one *DeliveryPlan, running RunningInstance, judged activity.Instance, byAgent map[string]activity.Node, observed map[string]staffing.MemberReadiness, compare func(RunningInstance) map[string]staffing.ApplyComparison,
	prepare func(staffing.MemberStart, staffing.Plan) (staffing.MemberStart, staffing.Plan)) {
	row := ApplyInstance{
		Instance: running.Name.String(), Template: running.Template,
		Project: running.Project, ProjectName: running.ProjectName,
		Notes: []string{}, Members: []ApplyMember{},
	}
	launch := running.state.Staffing()
	var comparison map[string]staffing.ApplyComparison
	if running.Built != nil {
		comparison = compare(running)
	}
	roster := launch.PlanApplyRoster(comparison, observed, running.Built != nil)
	if running.Built == nil {
		if roster.Broken {
			row.Error = running.Broken
			one.Apply.Instances = append(one.Apply.Instances, row)
		}
		return
	}
	plans := roster.Members
	prepared := map[string]staffing.MemberStart{}
	if prepare != nil {
		for _, start := range roster.InstructionUpdates(running.Built.Starts) {
			label := start.Name.String()
			prepared[label], plans[label] = prepare(start, plans[label])
		}
	}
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
		choice := plans[label]
		if checked, ok := prepared[label]; ok {
			start = checked
		}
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
	for _, purpose := range launch.ChangedWorkerProfiles(running.Built.workerProfiles) {
		addNote(display.ApplyWorkerNote(purpose))
	}

	if oldRecord {
		// Without a known process fingerprint a changed profile cannot be
		// distinguished from the one still running.
		addNote(display.ApplyLegacyNote())
	}
	// Activity reports members outside the new template alongside hired workers.
	for _, hired := range judged.Hired {
		label := hired.Agent.String()
		choice, included := plans[label]
		if !included {
			continue
		}
		short := domainname.ShortIn(hired.Agent, running.Name.Observation()).String()
		planned := plannedMember(running, staffing.MemberStart{}, hired.State.Slug(), short, nil, choice)
		one.Members[label] = planned
		row.Members = append(row.Members, applyMemberReading(planned, label, short))
	}
	if len(row.Members) > 0 {
		one.Apply.Instances = append(one.Apply.Instances, row)
		one.Apply.Count += len(row.Members)
	}
}

func plannedMember(teamInstance RunningInstance, start staffing.MemberStart, state, short string, changes []Change, choice staffing.Plan) PlannedMember {
	member := PlannedMember{
		Instance: teamInstance, Start: start, State: state,
		Plan: choice, Changes: changes,
	}
	if !member.CanApply() {
		member.Rule = display.ApplyBlockRule(choice.ApplyBlock())
		member.WhyNot = words.Errorf(member.Rule, i18n.English, short).Error()
		if choice.ApplyBlock() == staffing.ApplyInstructionsUnavailable && start.Instructions != nil && start.Instructions.ReasonDetail != "" {
			member.WhyNot += " " + start.Instructions.ReasonDetail
		}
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
		ConversationPreserved: planned.Plan.ConversationPreserved(),
		Rule:                  planned.Rule, WhyNot: planned.WhyNot,
	}
}

// compareDelivery reads settings and receipts without consulting live status.
func compareDelivery(running RunningInstance, cat *catalog.Catalog) map[string]staffing.ApplyComparison {
	launch := running.state.Staffing()
	out := make(map[string]staffing.ApplyComparison, len(running.Built.Starts))
	for _, start := range running.Built.Starts {
		label := start.Name.String()
		_, refresh, _ := harness.Lookup(start.Kind).InstructionMethod()
		out[label] = launch.CompareApply(staffing.ApplySettings{
			Name: label, Start: staffingfile.StartFingerprint(start.Kind.String(), start.Args),
			Env: staffingfile.EnvFingerprint(start.Env), InstructionRefresh: refresh,
		}, func(command, language string) (*staffing.RebuiltPrompt, error) {
			return rebuildDeliveryPrompt(cat, running, start, command, language)
		}, readLegacyPromptRule)
	}
	return out
}

// rebuildDeliveryPrompt builds the current settings with the receipt's executable
// and language and the running team instance's own project.
func rebuildDeliveryPrompt(cat *catalog.Catalog, running RunningInstance, start staffing.MemberStart, command, language string) (*staffing.RebuiltPrompt, error) {
	node, ok := running.Built.Instance.Template.Graph.Member(start.Short.String())
	if !ok {
		return nil, nil
	}
	if command == "" {
		command = executable()
	}
	run := prompt.Run{
		Instance: domainname.RunningNames(running.Built.Instance.Name), Executable: command, Base: running.Project, Lang: language,
		Reader: cat.Reader(), Sources: cat, Display: cat.Display,
	}
	built, err := prompt.Member(running.Built.Instance.Template, &node, run)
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
	compare func(RunningInstance) map[string]staffing.ApplyComparison
	Now     time.Time
}

// computeDelivery calculates drift without depending on a web DTO.
func computeDelivery(ctx context.Context, in deliveryInput) DeliveryPlan {
	one := DeliveryPlan{Apply: ApplyList{Instances: []ApplyInstance{}, Rex: ReadNote{OK: true}}, Members: map[string]PlannedMember{}}
	if in.Session.Err != nil {
		one.Apply.Rex = ReadNote{Text: in.Session.Err.Error()}
		return one
	}
	build := in.build
	if build == nil {
		build = buildInstance
	}
	compare := in.compare
	if compare == nil {
		compare = func(running RunningInstance) map[string]staffing.ApplyComparison {
			return compareDelivery(running, running.Catalog)
		}
	}
	for _, running := range buildRunningInstances(in.Views, in.Session, build) {
		read := in.Session.forRun(running.state)
		judged := judgeOf(running, read, in.Now)
		readiness := make(map[string]staffing.MemberReadiness, len(read.Agents))
		for _, agent := range agentsOf(read, running.Name) {
			readiness[agent.Agent.String()] = rexadapter.MemberReadiness(rexclient.ParseStatus(agent.Status))
		}
		planInstance(&one, running, judged.Instance, byAgentOf(judged.Instance), readiness, compare,
			func(start staffing.MemberStart, plan staffing.Plan) (staffing.MemberStart, staffing.Plan) {
				return prepareInstructionApply(ctx, running, read, start, plan)
			})
	}
	return one
}
