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
	"github.com/aq2bq/hergy/internal/settings/definitionyaml"
	"github.com/aq2bq/hergy/internal/settings/newteam"
	"github.com/aq2bq/hergy/internal/source"
)

// DefinitionDraft is the base of a new or copied folder. AgreementExists is
// distinct from empty text, so absence never silently creates a new document.
type DefinitionDraft struct {
	Team, Agreement string
	AgreementExists bool
}

// ReadDefinitionDraft reads or changes the selected resource.
func ReadDefinitionDraft(cat *catalog.Catalog, target Target) (DefinitionDraft, *Failure) {
	s := Scope{Catalog: cat}
	team, bad := s.ReadResource(target, Main)
	if bad != nil {
		return DefinitionDraft{}, &Failure{Missing: true, Text: i18n.Tf("error.copy_base_unreadable", cat.Display(bad.Path))}
	}
	if !team.Exists {
		return DefinitionDraft{}, &Failure{Text: i18n.Tf("error.copy_base_unreadable", cat.Display(team.Path)), Missing: true}
	}
	agree, bad := s.ReadResource(target, Agreement)
	if bad != nil {
		return DefinitionDraft{}, bad
	}
	return DefinitionDraft{Team: team.Text, Agreement: agree.Text, AgreementExists: agree.Exists}, nil
}

// definitionFolder carries the kind-specific plan, never a caller-supplied write
// function. The operation checks the draft before writing the folder; dependency
// I/O remains in newteam.Write, with its existing failure and cleanup behavior.
type definitionFolder struct {
	Draft     Draft
	Input     DraftInput
	Ops       []settings.DefinitionEdit
	Agreement *string
}

// createDefinition reads or changes the selected resource.
func (s Scope) createDefinition(ref domainplace.Ref, in definitionFolder) (Saved, *Failure) {
	if ref.Kind() != domainplace.Definition {
		return Saved{}, &Failure{Text: "not a definition"}
	}
	if _, err := domainname.NewDefinitionName(ref.Name()); err != nil {
		return Saved{}, &Failure{Field: "name", Text: i18n.Tf("error.new_name_pattern", ref.Name())}
	}
	dir := filepath.Dir(s.Catalog.TeamYAML(ref.Name(), ref.Place().Layer()))
	var written newteam.In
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
			text, err := definitionyaml.ApplyEdits(in.Draft.Team, s.Catalog.Display(before.Path), in.Ops)
			if err != nil {
				return "", &Failure{Text: err.Error()}
			}
			return text, nil
		},
		Check: func(_ File, text string) *Failure {
			var bad *Failure
			written, bad = s.checkDefinitionFolder(ref, in, text)
			return bad
		},
		Write: func(_ File, _ string) *Failure {
			if _, err := newteam.Write(written); err != nil {
				return &Failure{Text: err.Error(), Internal: true}
			}
			return nil
		},
	}
	return Save(source.Hash(""), false, spec)
}

func (s Scope) checkDefinitionFolder(ref domainplace.Ref, in definitionFolder, text string) (newteam.In, *Failure) {
	agree := in.Draft.Agree
	if in.Agreement != nil {
		agree = *in.Agreement
	}
	files := []scaffold.File{{Path: "team.yaml", Data: []byte(text)}}
	if in.Draft.AgreementExists || in.Agreement != nil {
		files = append(files, scaffold.File{Path: "agreement.md", Data: []byte(agree)})
	}
	written := newteam.In{Catalog: s.Catalog, Layer: ref.Place().Layer(), Name: ref.Name(), Lang: i18n.HandedLanguage(), Files: files, Starter: in.Draft.Starter, StarterRoles: in.Draft.StarterRoles, StarterProfile: in.Draft.StarterProfile, Carry: s.carryIn(in.Input)}
	// The screen compares the checked starter/copy basis with its edits.
	// Keep its existing errors, including missing unchosen dependencies;
	// only a new stopping sentence outside node: closes the save.
	baseline, bad := s.checkDefinitionDraft(in.Input, in.Draft, nil)
	if bad != nil {
		return written, bad
	}
	edited, bad := s.checkDefinitionDraft(in.Input, in.Draft, in.Ops)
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
	for _, problem := range s.checkDefinitionDraftAgreement(in.Input, in.Draft, agree).Problems {
		if problem.Sev == settings.Error {
			return written, &Failure{Text: problem.Text}
		}
	}
	return written, nil
}
