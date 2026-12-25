package agentcli

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/agentmodel"
)

var openCodeProfile = profileSettings{
	fields: ProfileFields{Model: true, Effort: true, EffortNeedsModel: true},
	read:   readOpenCodeProfile,
	expand: expandOpenCodeProfile,
	check:  checkOpenCodeProfile,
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

func readOpenCodeProfile(args []string, env map[string]string) LegacyProfileSettings {
	result := readModelArgs(args, env, opencodeModelFlags)
	config, err := readModelObject(env[EnvConfigContent])
	if err != nil {
		return result
	}
	model := config.text("model")
	if result.Settings.Model == "" {
		if model == "" && len(config["model"]) > 0 {
			ref, err := config.child("model")
			if err == nil && ref.text("providerID") != "" && ref.text("model") != "" {
				model = ref.text("providerID") + "/" + ref.text("model")
			}
		}
		result.Settings.Model = agentmodel.Model(model)
	}
	// Explicit CLI variants and the object form have their own precedence.
	// Leave those forms untouched when they cannot migrate to the same invocation.
	if result.Settings.Model == "" || strings.Contains(string(result.Settings.Model), "#") ||
		(len(config["model"]) > 0 && config.text("model") == "") {
		return LegacyProfileSettings{Args: args, Env: env, Settings: result.Settings}
	}
	if err := editOpenCodeModel(config, string(result.Settings.Model), func(options modelObject) {
		result.Settings.Effort = agentmodel.Effort(options.text("reasoningEffort"))
		if result.Settings.Effort != "" {
			delete(options, "reasoningEffort")
		}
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

func checkOpenCodeProfile(values agentmodel.Settings, _ []string, env map[string]string) []ProfileSettingsProblem {
	model := string(values.Model)
	provider, name, found := strings.Cut(model, "/")
	if values.Model != "" && (!found || provider == "" || name == "") {
		return []ProfileSettingsProblem{{"model", "model must use the provider/model format"}}
	}
	if values.Effort != "" && strings.Contains(model, "#") {
		return []ProfileSettingsProblem{{"effort", "effort requires a model without a variant suffix"}}
	}
	config, err := readModelObject(env[EnvConfigContent])
	if err == nil && values.Effort != "" {
		duplicate := false
		err = editOpenCodeModel(config, model, func(options modelObject) {
			duplicate = options.text("reasoningEffort") != ""
		})
		if duplicate {
			return []ProfileSettingsProblem{{"effort", fmt.Sprintf(duplicateProfileSetting, "effort")}}
		}
	}
	if err != nil {
		return []ProfileSettingsProblem{{"model", fmt.Sprintf("cannot merge OpenCode model settings with OPENCODE_CONFIG_CONTENT: %v", err)}}
	}
	return nil
}

func expandOpenCodeProfile(values agentmodel.Settings, args []string, env map[string]string, _ string) ([]string, map[string]string, error) {
	config, err := readModelObject(env[EnvConfigContent])
	if err != nil {
		return nil, nil, err
	}
	model := string(values.Model)
	config["model"] = jsonValue(model)
	if values.Effort != "" {
		if err := editOpenCodeModel(config, model, func(options modelObject) {
			options["reasoningEffort"] = jsonValue(values.Effort)
		}); err != nil {
			return nil, nil, err
		}
	}
	return args, openCodeProfileEnv(env, config), nil
}

func editOpenCodeModel(config modelObject, model string, edit func(modelObject)) error {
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
	edit(objects[len(objects)-1])
	for i := len(keys) - 1; i >= 0; i-- {
		parent, child := objects[i], objects[i+1]
		if len(child) == 0 {
			delete(parent, keys[i])
		} else {
			parent[keys[i]] = jsonValue(child)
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
