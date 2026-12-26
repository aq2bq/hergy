package resource

import (
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/profilecheck"
	"github.com/aq2bq/hergy/internal/settings/profileyaml"
)

func editResourceProfile(text, display string, entries []profilecheck.Entry, draft settings.ProfileDraft, original string) (string, error) {
	if strings.TrimSpace(text) == "" {
		text = "version: 1\n"
	}
	ops, err := resourceProfileOps(entries, draft, original)
	if err != nil {
		return "", err
	}
	out := text
	for _, op := range ops {
		edited, err := profileyaml.EditYAML([]byte(out), display, op)
		if err != nil {
			return "", err
		}
		out = string(edited)
	}
	return out, nil
}

// resourceProfileOps is the ops a panel's save means.
func resourceProfileOps(entries []profilecheck.Entry, draft settings.ProfileDraft, original string) ([]profileyaml.Op, error) {
	saved, found := resourceProfileEntry(entries, original)
	switch {
	case original == "":
		ops := []profileyaml.Op{profileyaml.AddEdit{Name: draft.Name, Kind: draft.Kind}}
		ops = appendModelOps(ops, draft.Name, draft, profilecheck.Entry{})
		if len(draft.Args) > 0 {
			ops = append(ops, profileyaml.ArgsEdit{Name: draft.Name, Args: draft.Args})
		}
		if len(draft.Env) > 0 {
			ops = append(ops, profileyaml.EnvEdit{Name: draft.Name, Pairs: draft.Env})
		}
		return ops, nil
	case !found:
		return nil, i18n.Errorf("error.edit_no_profile", original)
	}
	var ops []profileyaml.Op
	name := original
	if draft.Name != original {
		ops = append(ops, profileyaml.RenameEdit{Name: original, NewName: draft.Name})
		name = draft.Name
	}
	if draft.Kind != saved.Kind {
		ops = append(ops, profileyaml.KindEdit{Name: name, Kind: draft.Kind})
	}
	ops = appendModelOps(ops, name, draft, saved)
	if !slices.Equal(draft.Args, saved.Args) {
		ops = append(ops, profileyaml.ArgsEdit{Name: name, Args: draft.Args})
	}
	if !sameResourceEnv(draft.Env, saved.Env) {
		ops = append(ops, profileyaml.EnvEdit{Name: name, Pairs: draft.Env})
	}
	return ops, nil
}

func appendModelOps(ops []profileyaml.Op, name string, draft settings.ProfileDraft, saved profilecheck.Entry) []profileyaml.Op {
	next, old := draft.ModelSettings, saved.ModelSettings
	if next.Model != old.Model {
		ops = append(ops, profileyaml.SetModel(name, next.Model))
	}
	if next.Effort != old.Effort {
		ops = append(ops, profileyaml.SetEffort(name, next.Effort))
	}
	if next.Fast != old.Fast {
		ops = append(ops, profileyaml.SetFast(name, next.Fast))
	}
	return ops
}

// resourceProfileEntry is one name's entry in a file.
func resourceProfileEntry(entries []profilecheck.Entry, name string) (profilecheck.Entry, bool) {
	for _, entry := range entries {
		if entry.Name == name {
			return entry, true
		}
	}
	return profilecheck.Entry{}, false
}

// sameResourceEnv reports whether the pairs and the file's env are the same values,
// whatever order the screen shows them in.
func sameResourceEnv(pairs []settings.EnvPair, saved []settings.EnvPair) bool {
	if len(pairs) != len(saved) {
		return false
	}
	want := make(map[string]string, len(saved))
	for _, pair := range saved {
		want[pair.Key] = pair.Value
	}
	for _, pair := range pairs {
		if value, ok := want[pair.Key]; !ok || value != pair.Value {
			return false
		}
	}
	return true
}
