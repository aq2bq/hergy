package resource

import (
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/scaffold"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/settings/check"
	"github.com/aq2bq/hergy/internal/settings/newtemplate"
	"github.com/aq2bq/hergy/internal/settings/templatefile"
	"github.com/aq2bq/hergy/internal/settings/templateyaml"
	"github.com/aq2bq/hergy/internal/source"
)

// Draft keeps the starter/copy basis separate from saved resources.
type Draft struct {
	Place, Layer                          string
	Starter, StarterRoles, StarterProfile bool
	Team, Agree                           string
	AgreementExists                       bool
}

// DraftBase is the already selected source catalog of a template copy.
type DraftBase struct {
	Place   domainplace.Place
	Name    string
	Catalog *catalog.Catalog
}

// DraftInput is a draft's requested destination and chosen dependencies.
type DraftInput struct {
	Place                             domainplace.Place
	Name                              string
	Base                              *DraftBase
	CarryRoles, CarryProfiles         []string
	New, StarterRoles, StarterProfile bool
}
type t2Carry struct {
	Source          *catalog.Catalog
	Layer           string
	Roles, Profiles []string
}
type t2Chosen struct{ Roles, Profiles map[string]bool }

var memberField = regexp.MustCompile(`^members\[(\d+)\]`)
var t2WorkerField = regexp.MustCompile(`^workers\((\d+)\)$`)

func (s Scope) draftCatalog(in DraftInput) *catalog.Catalog {
	if t2IsCopyToGlobal(in) && s.Global != nil {
		return s.Global
	}
	return s.Catalog
}

func (in DraftInput) sourceCatalog() *catalog.Catalog {
	if in.Base == nil {
		return nil
	}
	return in.Base.Catalog
}

func t2NameProblems(cat *catalog.Catalog, in DraftInput) []settings.Problem {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return []settings.Problem{{Sev: settings.Error, Field: "name", Text: i18n.T("error.team_name_needed")}}
	}
	if _, err := domainname.NewTemplateName(name); err != nil {
		return []settings.Problem{{Sev: settings.Error, Field: "name", Text: i18n.Tf("error.new_name_pattern", name)}}
	}
	dir := filepath.Join(cat.LayerDir(in.Place.Layer()), "teams", name)
	if _, err := cat.Stat(dir); err == nil {
		return []settings.Problem{{Sev: settings.Error, Field: "name", Text: i18n.Tf("error.new_exists", name, cat.Display(dir))}}
	}
	return nil
}

func t2DraftWrites(cat, from *catalog.Catalog, row Draft, in DraftInput, teamTemplate string) []string {
	// The team.yaml text is the row with its ops applied, so the starter roles
	// and profile the save would write follow the members the row now has: a
	// starter name no member uses is not one the person chose (r-54b8, d-86b1).
	files := []scaffold.File{{Path: "team.yaml", Data: []byte(teamTemplate)}}
	if row.AgreementExists {
		files = append(files, scaffold.File{Path: "agreement.md"})
	}
	written, err := newtemplate.Plan(newtemplate.In{
		Catalog: cat, Layer: row.Layer, Name: in.Name, Lang: i18n.HandedLanguage(),
		Files: files, Starter: row.Starter, StarterRoles: row.StarterRoles, StarterProfile: row.StarterProfile,
		Carry: carryIn(in, from),
	})
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(written.Files)+len(written.Roles)+2)
	for _, paths := range [][]string{written.Files, written.Roles, written.CarryRoles} {
		for _, path := range paths {
			out = append(out, cat.Display(path))
		}
	}
	if written.Profile != "" {
		out = append(out, cat.Display(written.Profile))
	}
	if written.CarryProfileFile != "" {
		out = append(out, cat.Display(written.CarryProfileFile))
	}
	return out
}

func t2StarterFindings(row Draft, cat *catalog.Catalog, def *templatefile.File, findings []check.Finding) []check.Finding {
	roles := t2RoleNames(cat)
	profiles := t2ProfileNames(cat)
	out := make([]check.Finding, 0, len(findings))
	for _, finding := range findings {
		if member := t2MemberAt(def, finding.Field); member != nil {
			if finding.Kind == check.KindPrompt && strings.HasSuffix(finding.Field, ".role") {
				if _, held := cat.Role(member.Role); !held {
					if _, markdown := cat.LegacyRole(member.Role); !markdown {
						if row.StarterRoles && slices.Contains(scaffold.RoleNames, member.Role+".md") {
							// The save writes this role document; it is not missing.
							continue
						}
						finding.Text = t2ChooseRole(member.Name.String(), roles)
					}
				}
			}
			if finding.Stops && strings.HasSuffix(finding.Field, ".profile") {
				if row.StarterProfile && member.Profile == scaffold.ProfileName {
					// The save adds the starter profile; it is not missing.
					continue
				}
				// The person picks a profile where the member stands, so the
				// sentence says which profiles are there rather than how to
				// write the file (d-86b1).
				finding.Text = t2ChooseProfile(member.Name.String(), profiles)
			}
		}
		out = append(out, finding)
	}
	return out
}

func t2RoleNames(cat *catalog.Catalog) []string {
	var out []string
	for _, role := range cat.Roles() {
		if role.HasDocument {
			out = append(out, role.Name)
		}
	}
	return out
}

func t2ProfileNames(cat *catalog.Catalog) []string {
	profiles, _, err := cat.Profiles()
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(profiles))
	for name := range profiles {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func t2ChooseRole(member string, roles []string) string {
	if len(roles) == 0 {
		return i18n.Tf("error.role_to_choose_none", member)
	}
	return i18n.Tf("error.role_to_choose", member, strings.Join(roles, i18n.T("list.separator")))
}

func t2ChooseProfile(member string, profiles []string) string {
	if len(profiles) == 0 {
		return i18n.Tf("error.profile_to_choose_none", member)
	}
	return i18n.Tf("error.profile_to_choose", member, strings.Join(profiles, i18n.T("list.separator")))
}

func t2MemberAt(def *templatefile.File, field string) *settings.MemberNode {
	if def == nil || def.Graph == nil {
		return nil
	}
	m := memberField.FindStringSubmatch(field)
	if m == nil {
		return nil
	}
	i, err := strconv.Atoi(m[1])
	if err != nil || i < 0 || i >= len(def.Graph.Members) {
		return nil
	}
	return &def.Graph.Members[i]
}

func t2ChosenOf(in DraftInput) t2Chosen {
	out := t2Chosen{Roles: map[string]bool{}, Profiles: map[string]bool{}}
	for _, name := range in.CarryRoles {
		out.Roles[name] = true
	}
	for _, name := range in.CarryProfiles {
		out.Profiles[name] = true
	}
	return out
}

func t2IsCopyToGlobal(in DraftInput) bool {
	return in.Base != nil && in.Place.IsGlobal() && !in.Base.Place.IsGlobal()
}

func t2CarryOf(cat, from *catalog.Catalog, in DraftInput, def *templatefile.File) *t2Carry {
	if !t2IsCopyToGlobal(in) {
		return nil
	}
	if def == nil || def.Graph == nil {
		return nil
	}
	srcProfiles, err := from.LayerProfiles(source.LayerLocal)
	if err != nil {
		return nil
	}
	destProfiles, err := cat.LayerProfiles(source.LayerGlobal)
	if err != nil {
		return nil
	}
	out := &t2Carry{Source: from, Layer: source.LayerLocal, Roles: []string{}, Profiles: []string{}}
	roles, profiles := map[string]bool{}, map[string]bool{}
	role := func(name string) {
		if roles[name] {
			return
		}
		roles[name] = true
		if _, held := cat.LayerRole(source.LayerGlobal, name); held {
			return
		}
		if _, there := from.LayerRole(source.LayerLocal, name); !there {
			return
		}
		out.Roles = append(out.Roles, name)
	}
	profile := func(name string) {
		if profiles[name] {
			return
		}
		profiles[name] = true
		if _, held := destProfiles[name]; held {
			return
		}
		if _, there := srcProfiles[name]; !there {
			return
		}
		out.Profiles = append(out.Profiles, name)
	}
	for i := range def.Graph.Members {
		role(def.Graph.Members[i].Role)
		profile(def.Graph.Members[i].Profile)
	}
	for i := range def.Graph.Workers {
		profile(def.Graph.Workers[i].Profile)
	}
	return out
}

func (c *t2Carry) holdsRole(name string) bool    { return slices.Contains(c.Roles, name) }
func (c *t2Carry) holdsProfile(name string) bool { return slices.Contains(c.Profiles, name) }
func (c *t2Carry) display() string               { return c.Source.Display(c.Source.LayerDir(c.Layer)) }
func t2WorkerIndex(field string) (int, bool) {
	m := t2WorkerField.FindStringSubmatch(field)
	if m == nil {
		return 0, false
	}
	i, err := strconv.Atoi(m[1])
	return i, err == nil
}

func carryIn(in DraftInput, from *catalog.Catalog) *newtemplate.Carry {
	if !t2IsCopyToGlobal(in) || len(in.CarryRoles)+len(in.CarryProfiles) == 0 {
		return nil
	}
	return &newtemplate.Carry{
		Catalog: from, Layer: source.LayerLocal,
		Roles: in.CarryRoles, Profiles: in.CarryProfiles,
	}
}

func carryFindings(carry *t2Carry, chosen t2Chosen, def *templatefile.File, findings []check.Finding) []check.Finding {
	if carry == nil || def == nil || def.Graph == nil {
		return findings
	}
	place := i18n.T("place.global")
	dir := carry.display()
	out := make([]check.Finding, 0, len(findings))
	for _, finding := range findings {
		if member := t2MemberAt(def, finding.Field); member != nil {
			if strings.HasSuffix(finding.Field, ".role") && carry.holdsRole(member.Role) {
				if chosen.Roles[member.Role] {
					continue
				}
				finding.Text = i18n.Tf("error.role_to_carry", member.Name.String(), member.Role, place, dir, place)
			}
			if strings.HasSuffix(finding.Field, ".profile") && carry.holdsProfile(member.Profile) {
				if chosen.Profiles[member.Profile] {
					continue
				}
				finding.Text = i18n.Tf("error.profile_to_carry", member.Name.String(), member.Profile, place, dir, place)
			}
		}
		if i, ok := t2WorkerIndex(finding.Field); ok && i < len(def.Graph.Workers) {
			worker := def.Graph.Workers[i]
			if carry.holdsProfile(worker.Profile) {
				if chosen.Profiles[worker.Profile] {
					continue
				}
				finding.Text = i18n.Tf("error.workers_profile_to_carry", worker.From, worker.Purpose, worker.Profile, place, dir, place)
			}
		}
		out = append(out, finding)
	}
	return out
}

// DraftChecked contains the folder check and planned writes.
type DraftChecked struct {
	Row                   Draft
	Findings              []check.Finding
	NameProblems          []settings.Problem
	Template              *templatefile.File
	Draft, Display        string
	Writes                []string
	HasRoles, HasProfiles bool
	Carry                 *CopyCandidates
}

// CopyCandidates lists dependencies a template copy can bring.
type CopyCandidates struct{ Roles, Profiles []string }

// CheckTemplateDraft inspects the folder and its chosen dependencies together.
func (s Scope) CheckTemplateDraft(in DraftInput, ops []settings.TemplateEdit) (DraftChecked, *Failure) {
	var observation catalog.FileObservation
	from := observation.View(in.sourceCatalog())
	row, bad := readResourceDraft(in, from)
	if bad != nil {
		return DraftChecked{}, bad
	}
	return checkTemplateDraft(observation.View(s.draftCatalog(in)), from, in, row, ops)
}

func checkTemplateDraft(base, from *catalog.Catalog, in DraftInput, row Draft, ops []settings.TemplateEdit) (DraftChecked, *Failure) {
	name := in.Name
	if name == "" {
		name = "t2draft"
	}
	path := base.TeamYAML(name, row.Layer)
	display := base.Display(base.TeamYAML(in.Name, row.Layer))
	cat := base.With(path, row.Team).With(filepath.Join(filepath.Dir(path), "agreement.md"), row.Agree)
	report := check.InspectTemplate(check.TemplateInput{Catalog: cat, Name: name, Layer: row.Layer, Ops: ops})
	def, _ := cat.Template(name, row.Layer)
	draft, err := templateyaml.ApplyEdits(row.Team, display, ops)
	if err != nil {
		return DraftChecked{}, &Failure{Text: err.Error()}
	}
	// The findings are about the draft with the screen's edits applied, so the
	// members they are read against are that draft's members: a member rewritten
	// to a profile nobody holds is not the starter's member any more (n-8a71).
	judged := def
	if edited, _ := cat.With(path, draft).Template(name, row.Layer); edited != nil {
		judged = edited
	}
	findings := report.Problems
	if row.Starter {
		findings = t2StarterFindings(row, cat, judged, findings)
	}
	carry := t2CarryOf(base, from, in, judged)
	findings = carryFindings(carry, t2ChosenOf(in), judged, findings)
	hasProfiles, _ := newtemplate.HasProfiles(cat)
	out := DraftChecked{Row: row, Findings: findings, NameProblems: t2NameProblems(base, in), Template: def, Draft: draft, Display: display, Writes: t2DraftWrites(base, from, row, in, draft), HasRoles: newtemplate.HasRoles(cat), HasProfiles: hasProfiles}
	if carry != nil {
		out.Carry = &CopyCandidates{Roles: carry.Roles, Profiles: carry.Profiles}
	}
	return out, nil
}

// SaveTemplateDraft saves the checked destination through the folder sequence.
func (s Scope) SaveTemplateDraft(ref domainplace.Ref, in DraftInput, ops []settings.TemplateEdit, agreement *string) (Saved, *Failure) {
	if ref.Place() != in.Place || ref.Name() != in.Name {
		return Saved{}, &Failure{Text: "draft and destination identify different resources"}
	}
	row, bad := s.ReadResourceDraft(in)
	if bad != nil {
		return Saved{}, bad
	}
	return s.createTemplate(ref, templateFolder{Draft: row, Input: in, Ops: ops, Agreement: agreement})
}

// ReadResourceDraft reads the authoritative starter or copy basis.
func (s Scope) ReadResourceDraft(in DraftInput) (Draft, *Failure) {
	return readResourceDraft(in, in.sourceCatalog())
}

func readResourceDraft(in DraftInput, fromCatalog *catalog.Catalog) (Draft, *Failure) {
	out := Draft{Place: in.Place.API(), Layer: in.Place.Layer(), Starter: in.New, StarterRoles: in.StarterRoles, StarterProfile: in.StarterProfile}
	if in.New {
		files, err := scaffold.Template(i18n.HandedLanguage())
		if err != nil {
			return out, &Failure{Text: err.Error()}
		}
		out.AgreementExists = true
		for _, file := range files {
			switch file.Path {
			case "team.yaml":
				out.Team = string(file.Data)
			case "agreement.md":
				out.Agree = string(file.Data)
			}
		}
		return out, nil
	}
	if in.Base == nil {
		return out, &Failure{Status: 400, Text: "team: a new template needs new or base"}
	}
	from, err := Observe(domainplace.Template, in.Base.Place, in.Base.Name)
	if err != nil {
		return out, &Failure{Text: err.Error()}
	}
	draft, bad := ReadTemplateDraft(fromCatalog, ExistingTarget(from))
	if bad != nil {
		return out, bad
	}
	out.Team, out.Agree, out.AgreementExists = draft.Team, draft.Agreement, draft.AgreementExists
	return out, nil
}

// CheckTemplateDraftAgreement checks the rules beside the same copy/starter basis.
func (s Scope) CheckTemplateDraftAgreement(in DraftInput, text string) (check.DocReport, *Failure) {
	var observation catalog.FileObservation
	row, bad := readResourceDraft(in, observation.View(in.sourceCatalog()))
	if bad != nil {
		return check.DocReport{}, bad
	}
	return checkTemplateDraftAgreement(observation.View(s.Catalog), in, row, text), nil
}

func checkTemplateDraftAgreement(base *catalog.Catalog, in DraftInput, row Draft, text string) check.DocReport {
	name := in.Name
	if name == "" {
		name = "t2draft"
	}
	path := base.TeamYAML(name, row.Layer)
	cat := base.With(path, row.Team).With(filepath.Join(filepath.Dir(path), "agreement.md"), row.Agree)
	return check.Agreement(check.AgreementInput{Catalog: cat, Name: name, Place: row.Layer, Text: text})
}
