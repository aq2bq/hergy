package resource

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/scaffold"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/settings/newtemplate"
	"github.com/aq2bq/hergy/internal/settings/templateyaml"
	"github.com/aq2bq/hergy/internal/source"
)

// TemplateDraft is the base of a new or copied folder. AgreementExists is
// distinct from empty text, so absence never silently creates a new document.
type TemplateDraft struct {
	Team, Agreement string
	AgreementExists bool
}

// ReadTemplateDraft reads or changes the selected resource.
func ReadTemplateDraft(cat *catalog.Catalog, target Target) (TemplateDraft, *Failure) {
	s := Scope{Catalog: cat}
	teamTemplate, bad := s.ReadResource(target, Main)
	if bad != nil {
		return TemplateDraft{}, &Failure{Missing: true, Text: i18n.Tf("error.copy_base_unreadable", cat.Display(bad.Path))}
	}
	if !teamTemplate.Exists {
		return TemplateDraft{}, &Failure{Text: i18n.Tf("error.copy_base_unreadable", cat.Display(teamTemplate.Path)), Missing: true}
	}
	agree, bad := s.ReadResource(target, Agreement)
	if bad != nil {
		return TemplateDraft{}, bad
	}
	return TemplateDraft{Team: teamTemplate.Text, Agreement: agree.Text, AgreementExists: agree.Exists}, nil
}

// templateFolder carries the kind-specific plan, never a caller-supplied write
// function. The operation checks the draft before writing the folder; dependency
// I/O remains in newtemplate.Write, with its existing failure and cleanup behavior.
type templateFolder struct {
	Draft     Draft
	Input     DraftInput
	Ops       []settings.TemplateEdit
	Agreement *string
}

// createTemplate reads or changes the selected resource.
func (s Scope) createTemplate(ref domainplace.Ref, in templateFolder) (Saved, *Failure) {
	if ref.Kind() != domainplace.Template {
		return Saved{}, &Failure{Text: "not a template"}
	}
	if _, err := domainname.NewTemplateName(ref.Name()); err != nil {
		return Saved{}, &Failure{Field: "name", Text: i18n.Tf("error.new_name_pattern", ref.Name())}
	}
	dir := filepath.Dir(s.Catalog.TeamYAML(ref.Name(), ref.Place().Layer()))
	var written newtemplate.In
	spec := SaveOperation{
		Read: func() (File, *Failure) {
			if _, err := os.Stat(dir); err == nil {
				return File{}, &Failure{Field: "name", Text: i18n.Tf("error.new_exists", ref.Name(), s.Catalog.Display(dir))}
			} else if !errors.Is(err, os.ErrNotExist) {
				return File{}, &Failure{Text: err.Error()}
			}
			if bad := s.layerReady(ref); bad != nil {
				return File{}, bad
			}
			return File{Path: filepath.Join(dir, "team.yaml"), Hash: source.Hash("")}, nil
		},
		Edit: func(before File) (string, *Failure) {
			text, err := templateyaml.ApplyEdits(in.Draft.Team, s.Catalog.Display(before.Path), in.Ops)
			if err != nil {
				return "", &Failure{Text: err.Error()}
			}
			return text, nil
		},
		Check: func(_ File, text string) *Failure {
			var bad *Failure
			written, bad = s.checkTemplateFolder(ref, in, text)
			return bad
		},
		Write: func(_ File, _ string) *Failure {
			if _, err := newtemplate.Write(written); err != nil {
				return &Failure{Text: err.Error(), Internal: true}
			}
			return nil
		},
	}
	return Save(source.Hash(""), false, spec)
}

func (s Scope) checkTemplateFolder(ref domainplace.Ref, in templateFolder, text string) (newtemplate.In, *Failure) {
	agree := in.Draft.Agree
	if in.Agreement != nil {
		agree = *in.Agreement
	}
	files := []scaffold.File{{Path: "team.yaml", Data: []byte(text)}}
	if in.Draft.AgreementExists || in.Agreement != nil {
		files = append(files, scaffold.File{Path: "agreement.md", Data: []byte(agree)})
	}
	written := newtemplate.In{Catalog: s.Catalog, Layer: ref.Place().Layer(), Name: ref.Name(), Lang: i18n.HandedLanguage(), Files: files, Starter: in.Draft.Starter, StarterRoles: in.Draft.StarterRoles, StarterProfile: in.Draft.StarterProfile, Carry: carryIn(in.Input, in.Input.sourceCatalog())}
	// The screen compares the checked starter/copy basis with its edits.
	// Keep its existing errors, including missing unchosen dependencies;
	// only a new stopping sentence outside node: closes the save.
	var observation catalog.FileObservation
	base := observation.View(s.draftCatalog(in.Input))
	from := observation.View(in.Input.sourceCatalog())
	baseline, bad := checkTemplateDraft(base, from, in.Input, in.Draft, nil)
	if bad != nil {
		return written, bad
	}
	edited, bad := checkTemplateDraft(base, from, in.Input, in.Draft, in.Ops)
	if bad != nil {
		return written, bad
	}
	known := map[string]bool{}
	for _, finding := range baseline.Findings {
		if finding.Stops {
			known[finding.Text] = true
		}
	}
	for _, finding := range edited.Findings {
		if finding.Stops && !strings.HasPrefix(finding.Field, "node:") && !known[finding.Text] {
			return written, &Failure{Text: finding.Text, Field: finding.Field}
		}
	}
	for _, problem := range checkTemplateDraftAgreement(observation.View(s.Catalog), in.Input, in.Draft, agree).Problems {
		if problem.Sev == settings.Error {
			return written, &Failure{Text: problem.Text}
		}
	}
	return written, nil
}
