package agentcli

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/agentmodel"
)

var openCodeProfile = profileSettings{
	constraints: "Use `provider/model` for `model`. Using `effort` rules out a `#variant` suffix. Any `OPENCODE_CONFIG_CONTENT` must be JSON that can merge with these keys.",
	catalog:     modelCatalog{command: []string{"opencode", "models", "--standalone"}, parse: openCodeModelChoices},
	fields:      ProfileFields{Model: true, Effort: true, EffortNeedsModel: true},
	read:        readOpenCodeProfile,
	expand:      expandOpenCodeProfile,
	check:       checkOpenCodeProfile,
}

type modelObject map[string]json.RawMessage

func readModelObject(raw string) (modelObject, error) {
	config := make(modelObject)
	if strings.TrimSpace(raw) == "" {
		return config, nil
	}
	if err := json.Unmarshal([]byte(raw), &config); err != nil {
		return nil, err
	}
	if config == nil {
		return nil, fmt.Errorf("expected a JSON object")
	}
	return config, nil
}

func jsonValue(value any) json.RawMessage { return json.RawMessage(jsonText(value)) }

func (o modelObject) text(key string) string {
	var text string
	_ = json.Unmarshal(o[key], &text)
	return text
}

func (o modelObject) child(key string) (modelObject, error) { return readModelObject(string(o[key])) }

func readOpenCodeProfile(values agentmodel.Settings, args []string, env map[string]string) LegacyProfileSettings {
	result := LegacyProfileSettings{Args: args, Env: env}
	if openCodeHasModelOption(args, nil) {
		result.HasOptions = true
		return result
	}
	config, err := readModelObject(env[EnvConfigContent])
	if err != nil {
		return result
	}
	result.HasOptions = openCodeHasModelOption(nil, config)
	if !result.HasOptions {
		result.HasOptions, _ = openCodeHasEffortOption(config, string(values.Model))
	}
	model := config.text("model")
	if model == "" || strings.Contains(model, "#") {
		return result
	}
	result.Settings.Model = agentmodel.Model(model)
	if err := editOpenCodeModel(config, string(result.Settings.Model), func(options modelObject) bool {
		result.Settings.Effort = agentmodel.Effort(options.text("reasoningEffort"))
		if result.Settings.Effort == "" {
			return false
		}
		delete(options, "reasoningEffort")
		return true
	}); err != nil {
		return LegacyProfileSettings{Args: args, Env: env, Settings: result.Settings}
	}
	if model != "" {
		delete(config, "model")
	}
	if model != "" || result.Settings.Effort != "" {
		result.Env = openCodeProfileEnv(env, config)
	}
	return result
}

func openCodeHasModelOption(args []string, config modelObject) bool {
	return len(config["model"]) > 0 || readModelArgs(args, nil, opencodeModelFlags).modelOption
}

func openCodeHasEffortOption(config modelObject, model string) (present bool, err error) {
	err = editOpenCodeModel(config, model, func(options modelObject) bool {
		_, present = options["reasoningEffort"]
		return false
	})
	return present, err
}

func checkOpenCodeProfile(values agentmodel.Settings, args []string, env map[string]string) []agentmodel.Problem {
	model := string(values.Model)
	provider, name, found := strings.Cut(model, "/")
	if values.Model != "" && (!found || provider == "" || name == "") {
		return []agentmodel.Problem{modelProblem("model", "profile.model-provider-format")}
	}
	if values.Effort != "" && strings.Contains(model, "#") {
		return []agentmodel.Problem{modelProblem("effort", "profile.effort-no-variant")}
	}
	config, err := readModelObject(env[EnvConfigContent])
	if values.Model != "" && openCodeHasModelOption(args, config) {
		return []agentmodel.Problem{duplicateModelProblem("model")}
	}
	if err == nil && values.Effort != "" {
		var duplicate bool
		duplicate, err = openCodeHasEffortOption(config, model)
		if duplicate {
			return []agentmodel.Problem{duplicateModelProblem("effort")}
		}
	}
	if err != nil {
		return []agentmodel.Problem{modelProblem("model", "profile.model-inline-config-invalid", err)}
	}
	return nil
}

func expandOpenCodeProfile(values agentmodel.Settings, args []string, env map[string]string) ([]string, map[string]string, error) {
	config, err := readModelObject(env[EnvConfigContent])
	if err != nil {
		return nil, nil, err
	}
	model := string(values.Model)
	config["model"] = jsonValue(model)
	if values.Effort != "" {
		if err := editOpenCodeModel(config, model, func(options modelObject) bool {
			options["reasoningEffort"] = jsonValue(values.Effort)
			return true
		}); err != nil {
			return nil, nil, err
		}
	}
	return args, openCodeProfileEnv(env, config), nil
}

func editOpenCodeModel(config modelObject, model string, edit func(modelObject) bool) error {
	provider, modelID, ok := strings.Cut(model, "/")
	if !ok || provider == "" || modelID == "" {
		return nil
	}
	keys := []string{"providers", provider, "models", modelID, "settings"}
	objects := []modelObject{config}
	for _, key := range keys {
		child, err := objects[len(objects)-1].child(key)
		if err != nil {
			return err
		}
		objects = append(objects, child)
	}
	if !edit(objects[len(objects)-1]) {
		return nil
	}
	for i, key := range slices.Backward(keys) {
		parent, child := objects[i], objects[i+1]
		if len(child) == 0 {
			delete(parent, key)
		} else {
			parent[key] = jsonValue(child)
		}
	}
	return nil
}

func openCodeProfileEnv(env map[string]string, config modelObject) map[string]string {
	out := maps.Clone(env)
	if len(config) == 0 {
		delete(out, EnvConfigContent)
		if len(out) == 0 {
			return nil
		}
		return out
	}
	if out == nil {
		out = make(map[string]string)
	}
	out[EnvConfigContent] = jsonText(config)
	return out
}
