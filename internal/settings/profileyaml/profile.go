// Package profileyaml reads and edits profile files and decodes the versioned
// YAML format shared by Settings adapters.
package profileyaml

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"sync"

	"github.com/aq2bq/hergy/internal/domain/agentmodel"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"go.yaml.in/yaml/v3"
)

type rawProfiles struct {
	Version  *int                  `yaml:"version"`
	Profiles map[string]rawProfile `yaml:"profiles"`
}

type rawProfile struct {
	Kind   yaml.Node      `yaml:"kind"`
	Model  yaml.Node      `yaml:"model"`
	Effort yaml.Node      `yaml:"effort"`
	Fast   yaml.Node      `yaml:"fast"`
	Args   []any          `yaml:"args"`
	Env    map[string]any `yaml:"env"`
}

// profileCache holds one profiles.yaml's reading under the text's hash and the
// language (its errors are sentences in it): a serve asks for it for every team template
// template, and the YAML decode is the work it would otherwise do again. A
// caller gets its own map, because the catalog writes each profile's own path
// into what it read.
var (
	profileMu    sync.Mutex
	profileCache = map[[32]byte]profileResult{}
)

type profileResult struct {
	profiles map[string]settings.Profile
	err      error
}

// ParseProfiles reads one profiles.yaml, checking its version before anything
// else and then rejecting unknown keys.
func ParseProfiles(text, path string) (map[string]settings.Profile, error) {
	key := sha256.Sum256([]byte(path + "\x00" + text))
	profileMu.Lock()
	held, ok := profileCache[key]
	profileMu.Unlock()
	if !ok {
		held.profiles, held.err = parseProfiles(text, path)
		profileMu.Lock()
		profileCache[key] = profileResult{profiles: cloneProfiles(held.profiles), err: held.err}
		profileMu.Unlock()
	}
	if held.err != nil {
		return nil, held.err
	}
	return cloneProfiles(held.profiles), nil
}

// parseProfiles reads one profiles.yaml, checking its version before anything
// else and then rejecting unknown keys.
func parseProfiles(text, path string) (map[string]settings.Profile, error) {
	if _, err := ReadVersion(text, "profiles.yaml", path); err != nil {
		return nil, err
	}
	var raw rawProfiles
	if err := StrictDecode(text, &raw); err != nil {
		return nil, fmt.Errorf("%s: %s", path, CleanError(err))
	}
	out := make(map[string]settings.Profile, len(raw.Profiles))
	for name, value := range raw.Profiles {
		label := "profiles." + name
		profileName, err := domainname.ParseProfileName(name)
		if err != nil {
			return nil, i18n.Errorf("error.profile_name_pattern", label)
		}
		kind, err := ReadKind(&value.Kind, label+".kind")
		if err != nil {
			return nil, err
		}
		args, err := argsOf(value.Args, label+".args")
		if err != nil {
			return nil, err
		}
		env, err := envOf(value.Env, label+".env")
		if err != nil {
			return nil, err
		}
		var model agentmodel.Settings
		nodes := []yaml.Node{value.Model, value.Effort, value.Fast}
		for i, field := range modelSettingKeys {
			if nodes[i].Kind == 0 {
				continue
			}
			var value any
			if err := nodes[i].Decode(&value); err != nil {
				return nil, fmt.Errorf("%s.%s: %w", label, field, err)
			}
			if err := SetModelSettingValue(&model, field, value); err != nil {
				return nil, fmt.Errorf("%s.%s: %w", label, field, err)
			}
		}
		out[name] = settings.Profile{Name: profileName, Kind: kind, ModelSettings: model, Args: args, Env: env, Path: path}
	}
	return out, nil
}

// ReadKind resolves YAML aliases and requires a string agent name.
func ReadKind(node *yaml.Node, label string) (string, error) {
	var value string
	if node == nil || node.ShortTag() != "!!str" || node.Decode(&value) != nil || !settings.ValidAgentKind(value) {
		return "", i18n.Errorf("error.not_plain_kind", label)
	}
	return value, nil
}

// argsOf accepts only strings, so an unquoted number is an error; quote numbers.
func argsOf(value []any, label string) ([]string, error) {
	if value == nil {
		return nil, nil
	}
	out := make([]string, 0, len(value))
	for i, item := range value {
		text, ok := item.(string)
		if !ok {
			return nil, i18n.Errorf("error.arg_not_string", label, i)
		}
		if !settings.ValidArgument(text) {
			return nil, i18n.Errorf("error.arg_nul", label, i)
		}
		out = append(out, text)
	}
	return out, nil
}

// envOf accepts only a mapping of variable name to string value.
func envOf(value map[string]any, label string) (map[string]string, error) {
	if len(value) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(value))
	for key, item := range value {
		if !settings.ValidEnvName(key) {
			return nil, i18n.Errorf("error.not_variable_name", label, key)
		}
		text, ok := item.(string)
		if !ok {
			return nil, i18n.Errorf("error.env_not_string", label, key)
		}
		out[key] = text
	}
	return out, nil
}

// cloneProfiles is a map of its own, so a caller that writes a profile's path
// into it leaves the held reading as it was.
func cloneProfiles(in map[string]settings.Profile) map[string]settings.Profile {
	if in == nil {
		return nil
	}
	out := make(map[string]settings.Profile, len(in))
	for name, one := range in {
		if one.Args != nil {
			one.Args = append([]string(nil), one.Args...)
		}
		if one.Env != nil {
			env := make(map[string]string, len(one.Env))
			maps.Copy(env, one.Env)
			one.Env = env
		}
		out[name] = one
	}
	return out
}
