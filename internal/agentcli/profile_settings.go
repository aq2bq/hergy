package agentcli

import (
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/agentmodel"
	"github.com/aq2bq/hergy/internal/i18n"
)

// ProfileFields describes the settings a driver can take directly.
type ProfileFields struct {
	Model                bool `json:"model,omitempty"`
	Effort               bool `json:"effort,omitempty"`
	Fast                 bool `json:"fast,omitempty"`
	EffortNeedsModel     bool `json:"effortNeedsModel,omitempty"`
	FastByModel          bool `json:"fastByModel,omitempty"`
	FastMayBeUnavailable bool `json:"fastMayBeUnavailable,omitempty"`
}

type profileSettings struct {
	constraints string
	choices     ProfileChoices
	catalog     modelCatalog
	fields      ProfileFields
	read        func(agentmodel.Settings, []string, map[string]string) LegacyProfileSettings
	expand      func(agentmodel.Settings, []string, map[string]string) ([]string, map[string]string, error)
	check       func(agentmodel.Settings, []string, map[string]string) []agentmodel.Problem
}

// ProfileFields reports the settings supported by the selected CLI.
func (d Driver) ProfileFields() ProfileFields { return d.profile.fields }

// ProfileConstraintNote describes the driver's additional profile validation.
func (d Driver) ProfileConstraintNote() string { return d.profile.constraints }

// LegacyProfileSettings is the recognized settings and the CLI options left over.
type LegacyProfileSettings struct {
	Settings agentmodel.Settings
	Args     []string
	Env      map[string]string

	// HasOptions includes settings a driver recognizes but leaves in place.
	HasOptions bool

	modelOption, effortOption bool
}

// ReadProfileSettings extracts recognized settings from hand-written CLI options.
func (d Driver) ReadProfileSettings(values agentmodel.Settings, args []string, env map[string]string) LegacyProfileSettings {
	if d.profile.read == nil {
		return LegacyProfileSettings{Args: args, Env: env}
	}
	legacy := d.profile.read(values, args, env)
	legacy.HasOptions = legacy.HasOptions || legacy.Settings != (agentmodel.Settings{}) || legacy.modelOption || legacy.effortOption
	return legacy
}

func modelProblem(field, key string, args ...any) agentmodel.Problem {
	return agentmodel.Problem{Field: field, Key: key, Args: args}
}

func duplicateModelProblem(field string) agentmodel.Problem {
	return modelProblem(field, "profile.model-duplicate", field)
}

// ProfileSettingsProblems validates the model, effort, and fast keys against
// the selected CLI. An omitted key leaves the CLI default or the written CLI
// options in effect.
//
// A dedicated key requires driver support and cannot repeat a setting in args
// or env. Model and effort values must be non-empty strings without NUL
// characters. Fast must be true or false when set. Drivers can impose
// additional constraints.
func (d Driver) ProfileSettingsProblems(settings agentmodel.Settings, args []string, env map[string]string) []agentmodel.Problem {
	if settings == (agentmodel.Settings{}) {
		return nil
	}
	legacy := d.ReadProfileSettings(settings, args, env)
	fields := d.ProfileFields()
	var problems []agentmodel.Problem
	for _, item := range []struct {
		name                             string
		set, supported, duplicate, valid bool
	}{
		{"model", settings.Model != "", fields.Model, legacy.modelOption || legacy.Settings.Model != "", !strings.ContainsRune(string(settings.Model), 0)},
		{"effort", settings.Effort != "", fields.Effort, legacy.effortOption || legacy.Settings.Effort != "", !strings.ContainsRune(string(settings.Effort), 0)},
		{"fast", settings.Fast != agentmodel.FastUnset, fields.Fast, legacy.Settings.Fast != agentmodel.FastUnset, settings.Fast <= agentmodel.FastOff},
	} {
		if !item.set {
			continue
		}
		switch {
		case !item.supported:
			problems = append(problems, modelProblem(item.name, "profile.model-unsupported", item.name, d.kind.String()))
		case item.duplicate:
			problems = append(problems, duplicateModelProblem(item.name))
		case !item.valid:
			problems = append(problems, modelProblem(item.name, "profile.model-invalid", item.name))
		}
	}
	if fields.EffortNeedsModel && settings.Effort != "" && settings.Model == "" {
		problems = append(problems, modelProblem("effort", "profile.effort-needs-model"))
	}
	if len(problems) == 0 && d.profile.check != nil {
		problems = d.profile.check(settings, args, env)
	}
	return problems
}

// ExpandProfileSettings projects the dedicated settings into an invocation.
// A legacy profile goes through unchanged.
func (d Driver) ExpandProfileSettings(settings agentmodel.Settings, args []string, env map[string]string) ([]string, map[string]string, error) {
	if settings == (agentmodel.Settings{}) {
		return args, env, nil
	}
	if problems := d.ProfileSettingsProblems(settings, args, env); len(problems) > 0 {
		return nil, nil, i18n.Errorf(problems[0].Key, problems[0].Args...)
	}
	return d.profile.expand(settings, args, env)
}

type modelFlags struct {
	model, effort string
	shortModel    string
}

var claudeModelFlags = modelFlags{model: "--model", effort: "--effort"}
var agyModelFlags = modelFlags{model: "--model", effort: "--effort"}
var codexModelFlags = modelFlags{model: "-m", shortModel: "--model"}
var opencodeModelFlags = modelFlags{model: "--model", shortModel: "-m"}

func (f modelFlags) append(args []string, settings agentmodel.Settings) []string {
	if settings.Model != "" {
		args = append(args, f.model, string(settings.Model))
	}
	if f.effort != "" && settings.Effort != "" {
		args = append(args, f.effort, string(settings.Effort))
	}
	return args
}

// read consumes only recognized model options. The caller handles any
// remaining driver-specific settings at the same argument index.
func (f modelFlags) read(legacy *LegacyProfileSettings, args []string) int {
	if value, size := modelOptionValue(args, f.model, f.shortModel); size > 0 {
		legacy.modelOption = true
		if value == "" {
			legacy.Args = append(legacy.Args, args[:size]...)
		} else {
			legacy.Settings.Model = agentmodel.Model(value)
		}
		return size
	}
	if value, size := modelOptionValue(args, f.effort); size > 0 {
		legacy.effortOption = true
		if value == "" {
			legacy.Args = append(legacy.Args, args[:size]...)
		} else {
			legacy.Settings.Effort = agentmodel.Effort(value)
		}
		return size
	}
	return 0
}

func modelOptionValue(args []string, names ...string) (string, int) {
	value, size := optionValue(args, names...)
	if size == 0 && args[0] != "" && slices.Contains(names, args[0]) {
		return "", 1
	}
	return value, size
}

func optionValue(args []string, names ...string) (string, int) {
	for _, name := range names {
		if name == "" {
			continue
		}
		if args[0] == name && len(args) > 1 && args[1] != "--" {
			return args[1], 2
		}
		if value, ok := strings.CutPrefix(args[0], name+"="); ok {
			return value, 1
		}
		if len(name) == 2 {
			if value, ok := strings.CutPrefix(args[0], name); ok && value != "" {
				return value, 1
			}
		}
	}
	return "", 0
}

func readModelArgs(args []string, env map[string]string, flags modelFlags) LegacyProfileSettings {
	legacy := LegacyProfileSettings{Env: env}
	for len(args) > 0 {
		if args[0] == "--" {
			legacy.Args = append(legacy.Args, args...)
			break
		}
		if size := flags.read(&legacy, args); size > 0 {
			args = args[size:]
			continue
		}
		legacy.Args = append(legacy.Args, args[0])
		args = args[1:]
	}
	return legacy
}
