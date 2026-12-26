package check

import (
	"github.com/aq2bq/hergy/internal/domain/document"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/settings/prompt"
	"github.com/aq2bq/hergy/internal/settings/templatediff"
	"github.com/aq2bq/hergy/internal/settings/templateyaml"
)

// EffectLine is one member's part that a change moves, as the lines the prompt
// writes it with (spec-team templates 1.4.4, X3).
type EffectLine struct {
	Member  string   `json:"member"` // the agent name "<team>-<member>"
	Part    string   `json:"part"`   // "turns" or "workers"
	Removed []string `json:"removed"`
	Added   []string `json:"added"`
}

// EffectReport is what one tried change does (C4).
type EffectReport struct {
	Lines    []EffectLine `json:"lines"`
	Problems []Finding    `json:"problems"`
}

// TemplateEffect is what one more op would do, on top of the ops already in in.Ops
// (C4): the before/after templatediff.Of of the two views, written as the prompt's own
// lines, and the problems the op would add.
//
// The problems are counted whatever the two views read, because a template a
// screen draws still has problems a change can add (spec-team templates 1.9, 監査 R8): a
// template the change makes unreadable has the sentence itself as its one
// problem. The lines are the parts of a prompt the two views write, and those
// parts are read from a template whose turns cannot hold too (監査 R11), so a
// change that stops the template still shows the line it takes away. Only a
// view that does not read at all — a file that does not parse, an op that does
// not apply — leaves the lines empty.
func TemplateEffect(in TemplateInput, op settings.TemplateEdit) EffectReport {
	cat := in.Catalog
	if cat == nil {
		return EffectReport{}
	}
	afterIn := in
	afterIn.Ops = append(append([]settings.TemplateEdit(nil), in.Ops...), op)
	report := EffectReport{Problems: addedProblems(InspectTemplate(in), InspectTemplate(afterIn))}

	before, err := templateView(cat, in)
	if err != nil {
		return report
	}
	after, err := templateView(cat, afterIn)
	if err != nil {
		return report
	}
	report.Lines = effectLines(before.Run.Instance, before, after, templatediff.Of(before, after))
	return report
}

// templateView is one read state of a team template, as templatediff.Of wants it: the
// ops applied, laid over the catalog, with the profiles and the facts a prompt
// is built with. The template is read the way a screen's card needs it, so a
// change whose result stops the template (the last turn a member hands out,
// say) still has its parts compared and the line it takes away is shown (監査
// R11); the sentence itself is the problem the same change adds.
func templateView(cat *catalog.Catalog, in TemplateInput) (templatediff.View, error) {
	path := cat.TeamYAML(in.Name, in.Layer)
	text, err := cat.Reader().Read(document.Doc{Path: path})
	if err != nil {
		return templatediff.View{}, err
	}
	text, err = templateyaml.ApplyEdits(text, cat.Display(path), in.Ops)
	if err != nil {
		return templatediff.View{}, err
	}
	overlay := cat.With(path, text)
	def, err := overlay.TemplateForEffect(in.Name, in.Layer)
	if err != nil {
		return templatediff.View{}, err
	}
	profiles, _, err := cat.Profiles()
	if err != nil {
		return templatediff.View{}, err
	}
	return templatediff.View{
		Template: def, Profiles: profiles, ProfileRules: cat.ProfileRules(),
		Run: prompt.Run{
			Instance: domainname.TemplateNames(def.Name), Base: cat.Base(),
			Reader: overlay.Reader(), Sources: overlay, Display: overlay.Display,
		},
	}, nil
}

// effectLines is the changes grouped by member and part: one line per member and
// part, holding what left and what came in.
func effectLines(teamTemplate domainname.Naming, before, after templatediff.View, changes []templatediff.Change) []EffectLine {
	var lines []EffectLine
	index := map[[2]string]int{}
	add := func(member, part string, removed, added []string) {
		if len(removed) == 0 && len(added) == 0 {
			return
		}
		key := [2]string{member, part}
		if at, ok := index[key]; ok {
			lines[at].Removed = append(lines[at].Removed, removed...)
			lines[at].Added = append(lines[at].Added, added...)
			return
		}
		index[key] = len(lines)
		lines = append(lines, EffectLine{Member: member, Part: part, Removed: removed, Added: added})
	}
	for _, change := range changes {
		short, _ := domainname.ParseMemberName(change.Member)
		member := teamTemplate.Member(short)
		for _, part := range change.Parts {
			switch part.Part {
			case templatediff.Turns:
				add(member, "turns", turnEffectLines(teamTemplate, part.Removed), turnEffectLines(teamTemplate, part.Added))
			case templatediff.Workers:
				removed := workerEffectLines(change.Member, part.Removed, before)
				added := workerEffectLines(change.Member, part.Added, after)
				for _, changed := range part.Changed {
					removed = append(removed, workerItemLine(change.Member, changed.Name, before))
					added = append(added, workerItemLine(change.Member, changed.Name, after))
				}
				add(member, "workers", removed, added)
			case templatediff.Roster, templatediff.RoleDocument, templatediff.Agreements, templatediff.Launch, templatediff.Env:
				// A part the team template screen shows no line for: the figure's cards
				// only carry the turns and the workers (spec-team templates X3).
			}
		}
	}
	return lines
}

// turnEffectLines is the "ターンを渡す相手" lines of a change, exactly the prompt's
// own: the human's one line, or a member's line naming its agent name and role.
func turnEffectLines(teamTemplate domainname.Naming, names []templatediff.Named) []string {
	var out []string
	for _, named := range names {
		if named.Role == "" {
			out = append(out, i18n.T("turns.human_item"))
			continue
		}
		out = append(out, i18n.Tf("turns.member_item", teamTemplate.DisplayMember(named.Name), named.Role))
	}
	return out
}

// workerEffectLines is the "ワーカーの追加" lines of a change, exactly the prompt's
// own "<purpose> → <profile>". A name with a role is a member party, not a
// worker, and is left out.
func workerEffectLines(from string, names []templatediff.Named, view templatediff.View) []string {
	var out []string
	for _, named := range names {
		if named.Role != "" {
			continue
		}
		out = append(out, workerItemLine(from, named.Name, view))
	}
	return out
}

// workerItemLine is one worker's line, with the profile read from the template
// the name's side stands for: the before template for one taken away, the
// after template for one added.
func workerItemLine(from, purpose string, view templatediff.View) string {
	return i18n.Tf("workers.allowed_item", purpose, workerProfile(view, from, purpose))
}

// workerProfile is the profile a member hires a worker for, from the template a
// view holds, or "" when the template does not hold that worker.
func workerProfile(view templatediff.View, from, purpose string) string {
	if view.Template == nil {
		return ""
	}
	for _, worker := range view.Template.Graph.Workers {
		if worker.From == from && worker.Purpose.String() == purpose {
			return worker.Profile
		}
	}
	return ""
}

// addedProblems is the findings the after check has that the before one does
// not, compared by sentence, so a screen shows only what the change would add.
func addedProblems(before, after TemplateReport) []Finding {
	seen := map[string]bool{}
	for _, finding := range before.Problems {
		seen[finding.Text] = true
	}
	var out []Finding
	for _, finding := range after.Problems {
		if seen[finding.Text] {
			continue
		}
		out = append(out, finding)
	}
	return out
}
