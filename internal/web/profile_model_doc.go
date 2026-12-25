package web

import (
	"maps"
	"slices"

	"github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/agentmodel"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/profilecheck"
)

func p2StoredDocOf(entry profilecheck.Entry) p2Draft {
	driver := agentcli.Lookup(agentkind.FromProfile(entry.Kind))
	doc := p2Draft{Name: entry.Name, Kind: entry.Kind, Args: entry.Args, Env: p2EnvPairs(entry.Env)}
	doc.setModelSettings(driver.ProfileFields(), entry.ModelSettings)
	return doc
}

func (d *p2Draft) setModelSettings(fields agentcli.ProfileFields, values agentmodel.Settings) {
	if fields.Model {
		d.Model = string(values.Model)
	}
	if fields.Effort {
		d.Effort = string(values.Effort)
	}
	if fast, set := values.Fast.Bool(); fields.Fast && set {
		d.Fast = &fast
	}
}

// p2DocOf presents legacy options in the dedicated fields. Saving writes the
// displayed draft; merely reading keeps the original file and its hash.
func p2DocOf(entry profilecheck.Entry) p2Draft {
	doc := p2StoredDocOf(entry)
	if slices.ContainsFunc(entry.Problems, func(problem settings.Problem) bool { return problem.Sev == settings.Error }) {
		return doc
	}
	driver := agentcli.Lookup(agentkind.FromProfile(entry.Kind))
	env := make(map[string]string, len(entry.Env))
	for _, pair := range entry.Env {
		env[pair.Key] = pair.Value
	}
	legacy := driver.ReadProfileSettings(entry.Args, env)
	if slices.Equal(entry.Args, legacy.Args) && maps.Equal(env, legacy.Env) {
		return doc
	}
	values := entry.ModelSettings
	if values.Model == "" {
		values.Model = legacy.Settings.Model
	}
	if values.Effort == "" {
		values.Effort = legacy.Settings.Effort
	}
	if values.Fast == agentmodel.FastUnset {
		values.Fast = legacy.Settings.Fast
	}
	if len(driver.ProfileSettingsProblems(values, legacy.Args, legacy.Env)) > 0 {
		return doc
	}
	doc.Migrate = true
	doc.Args = legacy.Args
	doc.Env = make([]p2EnvJSON, 0, len(legacy.Env))
	for _, pair := range entry.Env {
		if value, found := legacy.Env[pair.Key]; found {
			doc.Env = append(doc.Env, p2EnvJSON{Key: pair.Key, Value: value})
		}
	}
	doc.setModelSettings(driver.ProfileFields(), values)
	return doc
}
