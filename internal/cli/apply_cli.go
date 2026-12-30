package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/aq2bq/hergy/internal/display"

	"github.com/aq2bq/hergy/internal/settings/environment"
	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/app"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/options"
)

// This file is hergy apply: the one operation that puts a saved template's
// drift into the team instances running from it (d-36ef, d-3d30). It reads the same plan
// the screens read, so the command line and the sheet cannot disagree about what
// differs or about the way hergy would put each member right.

// runApply is hergy apply [<member>...] [--team instance <team instance>] [--dry] [--json].
func runApply(ctx context.Context, env environment.Env, opts *options.Apply, stdout, stderr io.Writer) error {
	printed := false
	input := applyRequest(opts)
	input.Env = env
	input.Observe = cliEvents(stdout, stderr, env)
	input.Accepted = func(selection app.ApplySelection) { printBroken(stdout, selection.Broken); printed = true }
	result, err := app.Apply(ctx, input)
	if !printed {
		printBroken(stdout, result.Selection.Broken)
	}
	if err != nil {
		return operationError(err)
	}
	selection := result.Selection
	if opts.Dry {
		if err := printApplyPlan(stdout, result.Plan, selection.Selected, selection.Remaining, opts.JSON); err != nil {
			return err
		}
		return result.FinalError
	}
	if len(selection.Selected) == 0 {
		fmt.Fprintln(stdout, i18n.T("apply.nothing"))
	}
	printRemaining(stdout, selection.Remaining)
	return result.FinalError
}

// applyRequest transfers the checked flags and selection to the apply operation.
func applyRequest(opts *options.Apply) app.ApplyInput {
	return app.ApplyInput{
		Selection: staffing.ApplySelectionInput{Names: opts.Members, Instance: opts.Instance.String(), Policy: staffing.ContinueAvailable},
		Timeout:   opts.Timeout, Dry: opts.Dry, RequirePane: true,
	}
}

// printBroken says why a team instance's template cannot be built, and what to do: the
// reason hergy status writes, then hergy validate.
func printBroken(stdout io.Writer, broken []app.ApplyInstance) {
	for _, team := range broken {
		fmt.Fprintln(stdout, i18n.Tf("apply.broken_team", team.Instance, team.Error))
	}
	if len(broken) > 0 {
		fmt.Fprintln(stdout, i18n.T("apply.broken_fix"))
	}
}

type chosen = app.ApplyLeft

func groupByInstance(members []plannedMember) [][]plannedMember {
	return (app.ApplySelection{Selected: members}).Groups()
}

// applyHowWord is one way of applying, as a person reads it after it was done.
func applyHowWord(how staffing.Action) string {
	switch how {
	case staffing.Start:
		return i18n.T("apply.how_start")
	case staffing.Refresh:
		return i18n.T("apply.how_restart")
	case staffing.RewriteInstructions:
		return i18n.T("apply.how_rewrite_instructions")
	case staffing.ResumeWithInstructions:
		return i18n.T("apply.how_resume_instructions")
	case staffing.Cannot:
		return i18n.T("apply.how_cannot")
	default:
		return i18n.T("apply.how_resend")
	}
}

// applyPlanWord is one way of applying, as the plan says it: the words the
// sheet's mark uses (送り直し・起動・起動し直し), because nothing is done yet
// (d-3d30, d-7b45).
func applyPlanWord(how staffing.Action) string {
	switch how {
	case staffing.Start:
		return i18n.T("apply.plan_start")
	case staffing.Refresh:
		return i18n.T("apply.plan_restart")
	case staffing.RewriteInstructions:
		return i18n.T("apply.plan_rewrite_instructions")
	case staffing.ResumeWithInstructions:
		return i18n.T("apply.plan_resume_instructions")
	case staffing.Cannot:
		return i18n.T("apply.plan_cannot")
	default:
		return i18n.T("apply.plan_resend")
	}
}

// teamNotes is each team instance's own notes, by team instance name: a worker's changed profile
// is the team instance's note, not a member's change (d-36ef), and the command line says
// it where the sheet does (r-7aad).
func teamNotes(teams []app.ApplyInstance) map[string][]string {
	out := map[string][]string{}
	for _, team := range teams {
		if len(team.Notes) > 0 {
			out[team.Instance] = team.Notes
		}
	}
	return out
}

// printApplyPlan is --dry: what would be applied, how, and what it would change.
// The plan carries the team instances' own notes the way GET /api/apply does, so the
// command line and the sheet say the same thing.
func printApplyPlan(stdout io.Writer, plan deliveryPlan, selected []plannedMember, remaining []chosen, asJSON bool) error {
	notes := teamNotes(plan.Apply.Instances)
	if asJSON {
		list := jsonApplyList{Rex: jsonReadNote{OK: true}, Instances: []jsonApplyInstance{}}
		byTeam := map[string]int{}
		add := func(member plannedMember) {
			index, ok := byTeam[member.Instance.Name.String()]
			if !ok {
				own := notes[member.Instance.Name.String()]
				if own == nil {
					own = []string{}
				}
				list.Instances = append(list.Instances, jsonApplyInstance{
					Instance: member.Instance.Name.String(), Template: member.Instance.Template,
					Project: member.Instance.Project, ProjectName: member.Instance.ProjectName,
					Notes: own, Members: []jsonApplyMember{},
				})
				index = len(list.Instances) - 1
				byTeam[member.Instance.Name.String()] = index
			}
			shown := jsonApplyMember{
				Name: member.Start.Name.String(), Short: member.Start.Short.String(), Role: member.Start.Role,
				State: member.State, How: display.ApplyHow(member.Plan.Action()), Changes: display.ApplyChanges(member.Changes),
				CanApply: member.CanApply(), WhyNot: member.WhyNot,
				ConversationLost:      member.Plan.ConversationLost(),
				ConversationPreserved: member.Plan.ConversationPreserved(),
			}
			list.Instances[index].Members = append(list.Instances[index].Members, shown)
		}
		for _, member := range selected {
			add(member)
		}
		for _, one := range remaining {
			add(one.Member)
		}
		for i := range list.Instances {
			list.Count += len(list.Instances[i].Members)
		}
		out, err := json.Marshal(list)
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, string(out))
		return nil
	}
	if len(selected) == 0 && len(remaining) == 0 {
		fmt.Fprintln(stdout, i18n.T("apply.nothing"))
		return nil
	}
	fmt.Fprintln(stdout, i18n.T("apply.plan"))
	applied := map[string]bool{}
	for _, group := range groupByInstance(selected) {
		applied[group[0].Instance.Name.String()] = true
		fmt.Fprintf(stdout, "%s\n", group[0].Instance.Name)
		for _, note := range notes[group[0].Instance.Name.String()] {
			fmt.Fprintf(stdout, "  %s\n", note)
		}
		for _, member := range group {
			fmt.Fprintf(stdout, "  %s: %s\n", member.Start.Short.String(), applyPlanWord(member.Plan.Action()))
			for _, change := range member.Changes {
				fmt.Fprintf(stdout, "    - %s\n", change.Text)
			}
		}
	}
	// A team instance whose members are all left still shows the team instance's own notes: the
	// sheet shows them beside the members it cannot apply too.
	left := map[string]bool{}
	for _, one := range remaining {
		left[one.Member.Instance.Name.String()] = true
	}
	for _, team := range plan.Apply.Instances {
		if applied[team.Instance] || !left[team.Instance] {
			continue
		}
		fmt.Fprintf(stdout, "%s\n", team.Instance)
		for _, note := range team.Notes {
			fmt.Fprintf(stdout, "  %s\n", note)
		}
	}
	printRemaining(stdout, remaining)
	return nil
}

// printRemaining is the members that stay, with the sentence saying why.
func printRemaining(stdout io.Writer, remaining []chosen) {
	for _, one := range remaining {
		fmt.Fprintf(stdout, "%s\n", i18n.Tf("apply.left", one.Member.Start.Short.String(), one.WhyLeft))
	}
}
