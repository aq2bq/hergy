package agentcli

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/agentmodel"
	"github.com/aq2bq/hergy/internal/i18n"
)

const claudeSettingsOption = "--settings"

var claudeProfile = profileSettings{
	constraints: "When using `fast`, pass at most one `--settings` value as an inline JSON object with valid hooks. Leave `fastMode` out of that object.",
	choices: ProfileChoices{
		Models:  []ProfileModelChoice{{Name: "opus"}, {Name: "sonnet"}, {Name: "haiku"}, {Name: "fable"}},
		Efforts: []string{"low", "medium", "high", "xhigh", "max"},
	},
	fields: ProfileFields{Model: true, Effort: true, Fast: true, FastMayBeUnavailable: true},
	read:   readClaudeProfile,
	expand: expandClaudeProfile,
	check:  checkClaudeProfile,
}

func claudeSettingsArg(args []string) (index, size int, value string) {
	for i := range args {
		if args[i] == "--" {
			break
		}
		if value, size := optionValue(args[i:], claudeSettingsOption); size > 0 {
			return i, size, value
		}
	}
	return 0, 0, ""
}

func readClaudeProfile(_ agentmodel.Settings, args []string, env map[string]string) LegacyProfileSettings {
	result := readModelArgs(args, env, claudeModelFlags)
	index, size, value := claudeSettingsArg(result.Args)
	if size == 0 {
		return result
	}
	if _, nextSize, _ := claudeSettingsArg(result.Args[index+size:]); nextSize > 0 {
		return result
	}
	config, err := readModelObject(value)
	if err != nil {
		return result
	}
	var fast *bool
	if json.Unmarshal(config["fastMode"], &fast) == nil && fast != nil {
		result.Settings.Fast = agentmodel.FastFromBool(*fast)
		delete(config, "fastMode")
		if len(config) == 0 {
			result.Args = slices.Delete(result.Args, index, index+size)
		} else {
			result.Args = slices.Replace(result.Args, index, index+size, claudeSettingsOption, jsonText(config))
		}
	}
	return result
}

func checkClaudeProfile(values agentmodel.Settings, args []string, _ map[string]string) []agentmodel.Problem {
	if values.Fast == agentmodel.FastUnset {
		return nil
	}
	count := 0
	for len(args) > 0 && args[0] != "--" {
		if value, size := optionValue(args, claudeSettingsOption); size > 0 {
			if !strings.HasPrefix(strings.TrimSpace(value), "{") {
				return []agentmodel.Problem{modelProblem("fast", "profile.fast-needs-inline-settings")}
			}
			config, err := readModelObject(value)
			if err == nil {
				_, _, err = claudeStopHooks(config)
			}
			if err != nil {
				return []agentmodel.Problem{modelProblem("fast", "profile.fast-settings-invalid", err)}
			}
			if _, present := config["fastMode"]; present {
				return []agentmodel.Problem{duplicateModelProblem("fast")}
			}
			count++
			args = args[size:]
		} else if args[0] == claudeSettingsOption {
			return []agentmodel.Problem{modelProblem("fast", "profile.fast-settings-missing")}
		} else {
			args = args[1:]
		}
	}
	if count > 1 {
		return []agentmodel.Problem{modelProblem("fast", "profile.fast-settings-repeated")}
	}
	return nil
}

func expandClaudeProfile(values agentmodel.Settings, args []string, env map[string]string) ([]string, map[string]string, error) {
	out := slices.Concat(claudeModelFlags.append(nil, values), args)
	if fast, set := values.Fast.Bool(); set {
		index, size, value := claudeSettingsArg(out)
		config, err := readModelObject(value)
		if err != nil {
			return nil, nil, i18n.Errorf("profile.fast-settings-invalid", err)
		}
		config["fastMode"] = jsonValue(fast)
		if size == 0 {
			index = slices.Index(out, "--")
			if index < 0 {
				index = len(out)
			}
		}
		out = slices.Replace(out, index, index+size, claudeSettingsOption, jsonText(config))
	}
	return out, env, nil
}

func claudeStopHooks(config modelObject) (modelObject, []json.RawMessage, error) {
	hooks := make(modelObject)
	var stop []json.RawMessage
	if data, ok := config["hooks"]; ok {
		if err := json.Unmarshal(data, &hooks); err != nil {
			return nil, nil, err
		}
	}
	if data, ok := hooks["Stop"]; ok {
		if err := json.Unmarshal(data, &stop); err != nil {
			return nil, nil, err
		}
	}
	if hooks == nil {
		hooks = make(modelObject)
	}
	return hooks, stop, nil
}
