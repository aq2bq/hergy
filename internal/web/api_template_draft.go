package web

import (
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/settings/check"
	"github.com/aq2bq/hergy/internal/settings/resource"
	"github.com/aq2bq/hergy/internal/source"
)

// This file is the part of the team template kind that is about a template that is not
// there yet: a row added from the scaffold, a duplicate of another template,
// or a copy of one into the other place (spec-team templates B1-B3, B6, C8). The row
// stands on a base text rather than on a saved file, so its checks read the base
// with the row's own ops laid over it, and its save writes the whole folder.

// apiTemplatePreview is the topology tab's YAML preview (spec-team templates B7): the lines
// the row would write, each with what it stands for, and how they differ from
// the text the row stands on. The lines are the text a save would write, comments
// and all; the screen draws them and marks nothing of its own.
type apiTemplatePreview struct {
	Lines []check.YAMLLine `json:"lines"`
	Diff  check.RoleDiff   `json:"diff"`
}

// t2DraftRow is a template that is not there yet, as the server reads it: the
// text its two files stand on, the place and layer it would go into, whether the
// starter role documents and profile go with it, and whether the person chose
// them (r-54b8).
type t2DraftRow = resource.Draft

// t2DraftRowOf reads the base a row stands on: the starter files for a row added
// from the scaffold (spec-team templates B2), and the named template's own files for a
// duplicate or a copy (spec-team templates B3).
func (s *Server) t2DraftRowOf(in apiIn) (t2DraftRow, *apiErr) {
	query, bad := s.resourceDraftInput(in)
	if bad != nil {
		return t2DraftRow{}, bad
	}
	row, failure := s.resources().ReadResourceDraft(query)
	return row, s.resourceFailure(failure, nil, false)
}

// t2LineTexts is the text of a preview's lines, for a diff by line.
func t2LineTexts(lines []check.YAMLLine) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = line.Text
	}
	return out
}

// t2AgreeOfText is one layer's agreement read from a text rather than from the
// file: what a template that is not there yet would read (spec-team templates B2).
func (s *Server) t2AgreeOfText(name, layer, text string) *apiTemplateAgree {
	path := s.t2AgreeFile(name, layer)
	out := &apiTemplateAgree{Path: s.cat.Display(path)}
	if text == "" {
		return out
	}
	out.Has, out.Hash = true, source.Hash(text)
	out.Doc = r2DocOf(text, path)
	return out
}

// checkDraft answers what is wrong with a template that is not there yet, and
// carries what the screen draws it from (spec-team templates B2, B7). The base's two
// files are laid over the catalog at the paths the row would be written to, so
// the check reads the draft as if it were saved, and a row named after a
// template that is already there is checked as its own draft.
func (k apiTemplate) checkDraft(in apiIn) (any, *apiErr) {
	s := k.s
	body, bad := t2DecodeOps(in)
	if bad != nil {
		return nil, bad
	}
	query, bad := s.resourceDraftInput(in)
	if bad != nil {
		return nil, bad
	}
	result, failure := s.resources().CheckTemplateDraft(query, body.ops)
	if failure != nil {
		return nil, s.resourceFailure(failure, nil, false)
	}
	row := result.Row
	problems := make([]apiProblem, 0, len(result.NameProblems)+len(result.Findings))
	for _, p := range result.NameProblems {
		problems = append(problems, apiProblem{Sev: problemSeverity(p.Sev), At: "name", Field: p.Field, Text: p.Text})
	}
	problems = append(problems, t2FigureProblems(result.Findings, result.Display)...)
	var carry *apiCheckCarry
	if result.Carry != nil {
		carry = &apiCheckCarry{Roles: result.Carry.Roles, Profiles: result.Carry.Profiles}
	}
	return apiCheck{Problems: problems, Doc: s.t2DocWithAgree(result.Template, s.t2AgreeOfText(in.Name, row.Layer, row.Agree)), Draft: &apiCheckDraft{Name: in.Name, Place: in.Place.String(), Starter: row.Starter, Path: result.Display, Hash: source.Hash(""), Writes: result.Writes, HasRoles: result.HasRoles, HasProfiles: result.HasProfiles, Carry: carry}, Preview: apiTemplatePreview{Lines: check.YAMLLines(result.Draft), Diff: check.LineDiff(t2LineTexts(check.YAMLLines(row.Team)), t2LineTexts(check.YAMLLines(result.Draft)))}}, nil
}

// checkDraftAgreement answers what is wrong with the rules of a template that
// is not there yet: the same check the saved row's rules get (spec-team templates C6),
// with the base team.yaml laid over the catalog so its arrows are judged against
// the draft's turns.
func (k apiTemplate) checkDraftAgreement(in apiIn) (any, *apiErr) {
	body, bad := t2DecodeOps(in)
	if bad != nil {
		return nil, bad
	}
	if body.in.Doc == nil {
		return nil, refuse(422, "agreement: one document is needed")
	}
	query, bad := k.s.resourceDraftInput(in)
	if bad != nil {
		return nil, bad
	}
	checked, failure := k.s.resources().CheckTemplateDraftAgreement(query, body.in.Doc.Text)
	if failure != nil {
		return nil, k.s.resourceFailure(failure, nil, false)
	}
	return r2CheckAnswer(checked, false), nil
}

// saveFolder writes a template that is not there yet, whole (spec-team templates B2,
// B6, C8): its team.yaml (the base with the row's ops), its agreement.md (the
// base with the draft's document), and, for one made from the scaffold, the
// layer's role documents and the starter profile. A name problem, or a folder
// that has appeared since the check, stops it before anything is written.
func (k apiTemplate) saveFolder(name string, in apiIn) (any, *apiErr) {
	s := k.s
	ref, bad := s.resourceRef(domainplace.Template, in.Place.String(), name)
	if bad != nil {
		return nil, bad
	}
	body, bad := t2DecodeOps(in)
	if bad != nil {
		return nil, bad
	}
	query, bad := s.resourceDraftInput(in)
	if bad != nil {
		return nil, bad
	}
	var agreement *string
	if body.in.Doc != nil {
		agreement = &body.in.Doc.Text
	}
	_, failure := s.resources().SaveTemplateDraft(ref, query, body.ops, agreement)
	if failure != nil {
		return nil, s.resourceFailure(failure, nil, false)
	}
	return k.savedAnswer(name, in.Place.String()), nil
}
