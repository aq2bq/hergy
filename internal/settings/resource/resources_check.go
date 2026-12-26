package resource

import (
	"github.com/aq2bq/hergy/internal/domain/document"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/settings/check"
	"github.com/aq2bq/hergy/internal/settings/profilecheck"
	"github.com/aq2bq/hergy/internal/settings/templatefile"
	"github.com/aq2bq/hergy/internal/settings/templateyaml"
)

// Inspection accepts draft names: checking never creates a model name.
type Inspection struct {
	Kind                 domainplace.Kind
	Place                domainplace.Place
	Name, Original, Text string
	WholeText            bool
	Ops                  []settings.TemplateEdit
	Effect               *settings.TemplateEdit
	Profile              *settings.ProfileDraft
	Part                 Part
}

// Checked is the checker's complete result before transport projection.
type Checked struct {
	Team                 check.TemplateReport
	Document             check.DocReport
	Profiles             []settings.Problem
	Effect               *check.EffectReport
	Template             *templatefile.File
	Before, Edited, Path string
	Size, Limit          int
	Catalog              *catalog.Catalog
}

// CheckResource inspects a complete draft with the same kind-specific validators
// saving uses. Input names can be incomplete while a person is typing.
func (s Scope) CheckResource(in Inspection) (Checked, *Failure) {
	switch in.Kind {
	case domainplace.Role:
		return Checked{Document: check.Role(check.RoleInput{Catalog: s.Catalog, Place: in.Place.Layer(), Name: in.Name, Original: in.Original, Text: in.Text})}, nil
	case domainplace.Profile:
		path := s.Catalog.ProjectProfileFile()
		if in.Place.IsGlobal() {
			path = s.Catalog.SharedProfileFile()
		}
		var problems []settings.Problem
		if in.Profile != nil {
			text, _ := s.Catalog.Reader().Read(document.Doc{Path: path})
			entries, _ := profilecheck.ReadAll(text, s.Catalog.Display(path), s.Catalog.ProfileRules())
			problems = profilecheck.CheckDraft(*in.Profile, entries, in.Original, s.Catalog.ProfileRules())
		} else {
			_, problems = profilecheck.ReadAll(in.Text, s.Catalog.Display(path), s.Catalog.ProfileRules())
		}
		return Checked{Profiles: problems, Path: path}, nil
	case domainplace.Template:
		return s.checkTemplate(in)
	}
	return Checked{}, &Failure{Text: "unknown resource kind"}
}
func (s Scope) checkTemplate(in Inspection) (Checked, *Failure) {
	path := s.Catalog.TeamYAML(in.Name, in.Place.Layer())
	out := Checked{Path: path, Limit: check.TeamCharLimit}
	text, readErr := s.Catalog.Reader().Read(document.Doc{Path: path})
	if readErr != nil && in.Part == Agreement && !in.WholeText {
		return out, &Failure{Text: readErr.Error()}
	}
	out.Before = text
	edited, err := templateyaml.ApplyEdits(text, s.Catalog.Display(path), in.Ops)
	if err != nil {
		return out, &Failure{Text: err.Error()}
	}
	cat := s.Catalog.With(path, edited)
	out.Edited = edited
	out.Catalog = cat
	if in.Part == Agreement {
		return Checked{Document: check.Agreement(check.AgreementInput{Catalog: cat, Name: in.Name, Place: in.Place.Layer(), Text: in.Text}), Catalog: cat}, nil
	}
	if in.WholeText {
		cat = s.Catalog.With(path, in.Text)
		out.Edited = in.Text
		out.Catalog = cat
	}
	out.Team = check.InspectTemplate(check.TemplateInput{Catalog: cat, Name: in.Name, Layer: in.Place.Layer()})
	out.Template, _ = cat.Template(in.Name, in.Place.Layer())
	if out.Template != nil {
		out.Size = check.TemplateSizeChars(cat, out.Template)
	}
	if in.Effect != nil {
		report := check.TemplateEffect(check.TemplateInput{Catalog: s.Catalog, Name: in.Name, Layer: in.Place.Layer(), Ops: in.Ops}, *in.Effect)
		out.Effect = &report
	}
	return out, nil
}
