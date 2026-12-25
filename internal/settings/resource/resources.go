package resource

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/document"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/settings/check"
	"github.com/aq2bq/hergy/internal/settings/definitionyaml"
	"github.com/aq2bq/hergy/internal/settings/profilecheck"
	"github.com/aq2bq/hergy/internal/settings/resourcewrite"
	"github.com/aq2bq/hergy/internal/source"
)

// Observed is an existing resource observed on disk, including old names
// which cannot be used for a new resource. It never converts to a writable Ref.
type Observed struct {
	kind domainplace.Kind
	at   domainplace.Place
	name string
}

// Observe checks only the safety of an existing path component.
func Observe(kind domainplace.Kind, at domainplace.Place, name string) (Observed, error) {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
		return Observed{}, fmt.Errorf("invalid resource name: %q", name)
	}
	switch kind {
	case domainplace.Definition, domainplace.Role, domainplace.Profile:
	default:
		return Observed{}, errors.New("unknown resource kind")
	}
	return Observed{kind: kind, at: at, name: name}, nil
}

// Kind reads or changes the selected resource.
func (r Observed) Kind() domainplace.Kind { return r.kind }

// Place reads or changes the selected resource.
func (r Observed) Place() domainplace.Place { return r.at }

// Name reads or changes the selected resource.
func (r Observed) Name() string { return r.name }

// Target is either a checked model reference or an existing observation.
// Only SaveResource accepts the model reference alone.
type Target struct {
	model *domainplace.Ref
	seen  *Observed
}

// ModelTarget reads or changes the selected resource.
func ModelTarget(ref domainplace.Ref) Target { return Target{model: &ref} }

// ExistingTarget reads or changes the selected resource.
func ExistingTarget(ref Observed) Target { return Target{seen: &ref} }

// Values returns the kind, place, and name used to read the selected resource.
func (r Target) Values() (domainplace.Kind, domainplace.Place, string) {
	if r.model != nil {
		return r.model.Kind(), r.model.Place(), r.model.Name()
	}
	if r.seen != nil {
		return r.seen.kind, r.seen.at, r.seen.name
	}
	return domainplace.Kind(255), domainplace.Place{}, ""
}

// Part selects the independently versioned document of a definition.
type Part uint8

// Resource parts have independent hashes.
const (
	Main Part = iota
	Agreement
)

// Failure describes a domain refusal. HTTP chooses its representation.
type Failure struct {
	Text     string
	Field    string
	Path     string
	Conflict bool
	Internal bool
	Missing  bool
	Status   int
}

// Error reads or changes the selected resource.
func (e *Failure) Error() string { return e.Text }

// File is the exact current text and the fingerprint of its whole file.
type File struct {
	Path, Text, Hash string
	Exists           bool
}

// Scope supplies catalogs of the registered projects. Global references
// are read in all of them; no HTTP type or transport enters the operation.
type Scope struct {
	Catalog       *catalog.Catalog
	Global        *catalog.Catalog
	Registered    bool
	RenameChecker func(domainplace.Project) *Failure
	Projects      func() ([]*catalog.Catalog, error)
}

func (s Scope) path(target Target, part Part) (string, error) {
	kind, at, name := target.Values()
	if name == "" && kind != domainplace.Profile {
		return "", errors.New("resource name is empty")
	}
	if !at.IsGlobal() && at.Project().Compare(s.Catalog.Base()) != domainplace.Same {
		return "", errors.New("resource belongs to another project")
	}
	if part != Main && (part != Agreement || kind != domainplace.Definition) {
		return "", errors.New("unknown resource document")
	}
	layer := at.Layer()
	switch kind {
	case domainplace.Definition:
		path := s.Catalog.TeamYAML(name, layer)
		if part == Agreement {
			path = filepath.Join(filepath.Dir(path), "agreement.md")
		}
		return path, nil
	case domainplace.Role:
		return s.Catalog.RolePath(at.API(), name), nil
	case domainplace.Profile:
		return filepath.Join(s.Catalog.LayerDir(layer), "profiles.yaml"), nil
	}
	return "", errors.New("unknown resource kind")
}

// ReadResource preserves the distinction between missing and unreadable files.
func (s Scope) ReadResource(target Target, part Part) (File, *Failure) {
	path, err := s.path(target, part)
	if err != nil {
		return File{}, &Failure{Text: err.Error()}
	}
	there, readable, why := s.Catalog.FileState(path)
	if !readable {
		if why == "" {
			_, err := s.Catalog.Reader().Read(document.Doc{Path: path})
			if err != nil {
				why = err.Error()
			} else {
				why = "file cannot be read: " + path
			}
		}
		return File{}, &Failure{Text: why, Path: path}
	}
	out := File{Path: path, Hash: source.Hash(""), Exists: there}
	if !there {
		return out, nil
	}
	text, err := s.Catalog.Reader().Read(document.Doc{Path: path})
	if err != nil {
		return out, &Failure{Text: err.Error(), Path: path}
	}
	out.Text, out.Hash = text, source.Hash(text)
	return out, nil
}

// Edit expresses the kind-specific change. Profile edits apply to the
// complete containing file; definition operations preserve untouched lines.
type Edit struct {
	Part     Part
	Text     string
	Ops      []settings.DefinitionEdit
	Profile  *settings.ProfileDraft
	Original *Observed
	Hash     string
	// MissingHash preserves the role panel's historical empty missing-file token.
	MissingHash bool
	RenameUsers bool
	Create      bool
}

// SavePanel carries out the write selected by the edit's source and name.
func (s Scope) SavePanel(ref domainplace.Ref, in Edit, copied bool) (Saved, *Failure) {
	panel := settings.PanelEdit{Destination: ref.Name(), HasCopySource: copied}
	if in.Original != nil {
		panel.Original = in.Original.Name()
	}
	switch panel.Operation() {
	case settings.RenamePanel:
		return s.RenameResource(*in.Original, ref, in)
	case settings.CopyPanel:
		return s.CopyResource(ref, in)
	default:
		return s.SaveResource(ref, in)
	}
}

// Saved is the shared resource model.
type Saved struct {
	File
	PreviousPath string
	References   []string
}

// SaveOperation supplies the resource-specific steps of a conditional save.
type SaveOperation struct {
	Read  func() (File, *Failure)
	Edit  func(File) (string, *Failure)
	Check func(File, string) *Failure
	Write func(File, string) *Failure
	After func() *Failure
}

// Save is the only saving sequence. Kind definitions cannot reorder
// reading, unreadable refusal, conflict, validation, conditional write or cleanup.
func Save(expected string, missingHash bool, d SaveOperation) (Saved, *Failure) {
	before, bad := d.Read()
	if bad != nil {
		return Saved{}, bad
	}
	hash := before.Hash
	if !before.Exists && missingHash {
		hash = ""
	}
	if expected != hash {
		return Saved{}, &Failure{Text: "changed", Path: before.Path, Conflict: true}
	}
	after, bad := d.Edit(before)
	if bad != nil {
		return Saved{}, bad
	}
	if bad = d.Check(before, after); bad != nil {
		return Saved{}, bad
	}
	if bad = d.Write(before, after); bad != nil {
		return Saved{}, bad
	}
	if d.After != nil {
		if bad = d.After(); bad != nil {
			return Saved{}, bad
		}
	}
	return Saved{File: File{Path: before.Path, Text: after, Hash: source.Hash(after), Exists: true}}, nil
}

// SaveResource writes a checked destination through the common resource sequence.
// A rename preflights every reference before the first write and writes the
// references before changing the resource's own name.
func (s Scope) SaveResource(ref domainplace.Ref, in Edit) (Saved, *Failure) {
	if ref.Name() == "" {
		return Saved{}, &Failure{Field: "name", Text: "resource name is empty"}
	}
	return s.saveResourceRef(ref, in)
}
func (s Scope) saveResourceRef(ref domainplace.Ref, in Edit) (Saved, *Failure) {
	if in.Original != nil && (in.Original.Kind() != ref.Kind() || in.Original.Place() != ref.Place()) {
		return Saved{}, &Failure{Text: "rename source and destination have different kinds or places"}
	}
	target := ModelTarget(ref)
	old := target
	if in.Original != nil {
		old = ExistingTarget(*in.Original)
	}
	path, err := s.path(target, in.Part)
	if err != nil {
		return Saved{}, &Failure{Text: err.Error()}
	}
	oldPath, err := s.path(old, in.Part)
	if err != nil {
		return Saved{}, &Failure{Text: err.Error()}
	}
	if bad := s.layerReady(ref); bad != nil {
		return Saved{}, bad
	}
	var refs []resourceRewrite
	d := SaveOperation{
		Read: func() (File, *Failure) {
			return s.readResourceReplacement(ref, old, target, in, path, oldPath)
		},
		Edit: func(before File) (string, *Failure) { return s.ApplyEdit(path, before, in) },
		Check: func(before File, text string) *Failure {
			if bad := s.CheckUpdatedText(ref, in.Part, before, text); bad != nil {
				// A complete YAML text historically omits its own file prefix;
				// operation-based edits keep the checker's complete sentence.
				if ref.Kind() == domainplace.Definition && in.Part == Main && in.Ops == nil {
					bad.Text = strings.TrimPrefix(bad.Text, s.Catalog.Display(path)+": ")
				}
				return bad
			}
			if in.RenameUsers && in.Original != nil && in.Original.Name() != ref.Name() {
				var bad *Failure
				refs, bad = s.prepareResourceReferences(*in.Original, ref)
				return bad
			}
			return nil
		},
		Write: func(before File, text string) *Failure {
			if bad := writeResourceReferences(refs); bad != nil {
				return bad
			}
			hash := before.Hash
			if oldPath != path {
				hash = source.Hash("")
			}
			if err := resourcewrite.WriteIfUnchanged(path, hash, text); err != nil {
				return resourceWriteFailure(err, path, refs)
			}
			return nil
		},
		After: func() *Failure {
			if oldPath != path {
				if err := os.Remove(oldPath); err != nil {
					return resourceWriteFailure(err, oldPath, refs)
				}
			}
			return nil
		},
	}
	out, bad := Save(in.Hash, in.MissingHash, d)
	if bad == nil {
		out.PreviousPath = oldPath
		out.Path = path
		for _, one := range refs {
			out.References = append(out.References, one.path)
		}
	}
	return out, bad
}

func (s Scope) layerReady(ref domainplace.Ref) *Failure {
	dir := s.Catalog.LayerDir(ref.Place().Layer())
	key := "error.teams_no_layer"
	switch ref.Kind() {
	case domainplace.Role:
		key = "error.roles_no_layer"
	case domainplace.Profile:
		key = "error.profiles_no_layer"
	default:
	}
	if _, err := os.Stat(dir); err != nil {
		return &Failure{Text: i18n.Tf(key, s.Catalog.Display(dir))}
	}
	if ref.Kind() == domainplace.Role {
		if err := os.MkdirAll(filepath.Join(dir, "roles"), 0755); err != nil {
			return &Failure{Text: err.Error()}
		}
	}
	return nil
}
func resourceWriteFailure(err error, path string, refs []resourceRewrite) *Failure {
	if len(refs) > 0 {
		return referenceWriteFailure(err, refs, len(refs), path)
	}
	return &Failure{Text: err.Error(), Path: path, Conflict: errors.Is(err, resourcewrite.ErrChanged), Internal: !errors.Is(err, resourcewrite.ErrChanged)}
}

// CheckUpdatedText rejects new stopping problems in the edited resource.
func (s Scope) CheckUpdatedText(ref domainplace.Ref, part Part, before File, text string) *Failure {
	known := map[string]bool{}
	// Profiles have always refused every error in the resulting whole file.
	if before.Exists && ref.Kind() != domainplace.Profile {
		for _, p := range s.resourceProblems(ref, part, before.Path, before.Text) {
			known[p] = true
		}
	}
	for _, p := range s.resourceProblems(ref, part, before.Path, text) {
		if !known[p] {
			return &Failure{Text: p}
		}
	}
	return nil
}
func (s Scope) resourceProblems(ref domainplace.Ref, part Part, path, text string) []string {
	switch ref.Kind() {
	case domainplace.Definition:
		if part == Agreement {
			return documentStops(check.Agreement(check.AgreementInput{Catalog: s.Catalog, Name: ref.Name(), Place: ref.Place().Layer(), Text: text}))
		}
		var out []string
		for _, p := range check.Team(check.TeamInput{Catalog: s.Catalog.With(path, text), Name: ref.Name(), Layer: ref.Place().Layer()}).Problems {
			if p.Stops && (p.Kind != check.KindGraph || !strings.HasPrefix(p.Field, "node:")) {
				out = append(out, p.Text)
			}
		}
		return out
	case domainplace.Role:
		return documentStops(check.Role(check.RoleInput{Catalog: s.Catalog, Name: ref.Name(), Place: ref.Place().Layer(), Text: text}))
	case domainplace.Profile:
		_, ps := profilecheck.ReadAll(text, s.Catalog.Display(path), s.Catalog.ProfileRules())
		var out []string
		for _, p := range ps {
			if p.Sev == settings.Error {
				out = append(out, p.Text)
			}
		}
		return out
	}
	return nil
}
func documentStops(report check.DocReport) []string {
	var out []string
	for _, p := range report.Problems {
		if p.Sev == settings.Error {
			out = append(out, p.Text)
		}
	}
	return out
}

// NewRef is the boundary parser for a new, checked destination.
func NewRef(kind domainplace.Kind, at domainplace.Place, n string) (domainplace.Ref, error) {
	switch kind {
	case domainplace.Definition:
		v, e := domainname.ParseDefinitionName(n)
		return domainplace.DefinitionRef(at, v), e
	case domainplace.Role:
		v, e := domainname.ParseRoleName(n)
		if e != nil {
			return domainplace.Ref{}, i18n.Errorf("error.role_name_pattern", n)
		}
		return domainplace.RoleRef(at, v), nil
	case domainplace.Profile:
		v, e := domainname.ParseProfileName(n)
		return domainplace.ProfileRef(at, v), e
	}
	return domainplace.Ref{}, errors.New("unknown resource kind")
}

// SaveProfilesFile saves the containing file, whose conflict unit is all profiles.
func (s Scope) SaveProfilesFile(at domainplace.Place, hash, text string) (Saved, *Failure) {
	return s.saveResourceRef(domainplace.ProfileRef(at, domainname.ProfileName{}), Edit{Text: text, Hash: hash})
}

// ApplyEdit applies an edit to the resource snapshot read by the caller.
func (s Scope) ApplyEdit(path string, before File, in Edit) (string, *Failure) {
	text := in.Text
	if in.Profile != nil {
		entries, _ := profilecheck.ReadAll(before.Text, s.Catalog.Display(path), s.Catalog.ProfileRules())
		original := ""
		if in.Original != nil {
			original = in.Original.Name()
		}
		out, err := editResourceProfile(before.Text, s.Catalog.Display(path), entries, *in.Profile, original)
		if err != nil {
			return "", &Failure{Text: err.Error()}
		}
		text = out
	}
	if in.Ops != nil {
		edited, err := definitionyaml.ApplyEdits(before.Text, s.Catalog.Display(path), in.Ops)
		if err != nil {
			return "", &Failure{Text: err.Error()}
		}
		text = edited
	}
	return text, nil
}

// CopyResource saves the role/profile snapshot supplied by the caller. A
// definition copy uses SaveDefinitionDraft and reads its source again.
func (s Scope) CopyResource(ref domainplace.Ref, in Edit) (Saved, *Failure) {
	in.Original = nil
	in.Create = true
	return s.SaveResource(ref, in)
}

// RenameResource uses a checked new destination and an observed source.
func (s Scope) RenameResource(old Observed, next domainplace.Ref, in Edit) (Saved, *Failure) {
	in.Original = &old
	return s.SaveResource(next, in)
}

func (s Scope) readResourceReplacement(ref domainplace.Ref, old, target Target, in Edit, path, oldPath string) (File, *Failure) {
	current, bad := s.ReadResource(old, in.Part)
	if bad != nil {
		return current, bad
	}
	if in.Create && ref.Kind() == domainplace.Role && current.Exists {
		return current, &Failure{Field: "name", Text: i18n.Tf("error.role_name_taken", ref.Name(), s.Catalog.Display(path))}
	}
	if oldPath != path {
		if _, bad := s.ReadResource(target, in.Part); bad != nil {
			return current, bad
		}
		if _, err := os.Stat(path); err == nil {
			return current, &Failure{Field: "name", Text: i18n.Tf("error.role_name_taken", ref.Name(), s.Catalog.Display(path))}
		}
	}
	return current, nil
}
