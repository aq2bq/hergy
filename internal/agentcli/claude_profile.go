package agentcli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/agentmodel"
)

const claudeSettingsOption = "--settings"

var claudeProfile = profileSettings{
	fields: ProfileFields{Model: true, Effort: true, Fast: true},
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

func readClaudeProfile(args []string, env map[string]string) LegacyProfileSettings {
	result := readModelArgs(args, env, claudeModelFlags)
	index, size, value := claudeSettingsArg(result.Args)
	if size == 0 {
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

func checkClaudeProfile(values agentmodel.Settings, args []string, _ map[string]string) []ProfileSettingsProblem {
	if values.Fast == agentmodel.FastUnset {
		return nil
	}
	count := 0
	for len(args) > 0 && args[0] != "--" {
		if _, size := optionValue(args, claudeSettingsOption); size > 0 {
			count++
			args = args[size:]
		} else if args[0] == claudeSettingsOption {
			return []ProfileSettingsProblem{{"fast", "fast requires a value for Claude --settings"}}
		} else {
			args = args[1:]
		}
	}
	if count > 1 {
		return []ProfileSettingsProblem{{"fast", "fast requires at most one Claude --settings argument"}}
	}
	return nil
}

func expandClaudeProfile(values agentmodel.Settings, args []string, env map[string]string, cwd string) ([]string, map[string]string, error) {
	out := slices.Concat(claudeModelFlags.append(nil, values), args)
	if fast, set := values.Fast.Bool(); set {
		index, size, value := claudeSettingsArg(out)
		if size > 0 && !strings.HasPrefix(strings.TrimSpace(value), "{") {
			path := value
			if !filepath.IsAbs(path) {
				path = filepath.Join(cwd, path)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return nil, nil, fmt.Errorf("read Claude --settings for fast: %w", err)
			}
			value = string(data)
		}
		config, err := readModelObject(value)
		if err != nil {
			return nil, nil, fmt.Errorf("read Claude --settings for fast: %w", err)
		}
		if _, present := config["fastMode"]; present {
			return nil, nil, fmt.Errorf(duplicateProfileSetting, "fast")
		}
		if _, _, err := claudeStopHooks(config); err != nil {
			return nil, nil, fmt.Errorf("read Claude --settings hooks for fast: %w", err)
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
