package agentcli

import (
	"slices"
	"strconv"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/agentmodel"
)

const (
	codexEffort      = "model_reasoning_effort"
	codexTier        = "service_tier"
	codexFastFeature = "features.fast_mode"
)

var codexProfile = profileSettings{
	fields: ProfileFields{Model: true, Effort: true, Fast: true},
	read:   readCodexProfile,
	expand: expandCodexProfile,
	check:  checkCodexProfile,
}

func readCodexProfile(args []string, env map[string]string) LegacyProfileSettings {
	result := LegacyProfileSettings{Env: env}
	var tier, feature agentmodel.Fast
	for len(args) > 0 {
		if args[0] == "--" {
			result.Args = append(result.Args, args...)
			break
		}
		if size := codexModelFlags.read(&result.Settings, args); size > 0 {
			args = args[size:]
			continue
		}
		value, size := optionValue(args, "-c", "--config")
		key, raw, assignment := strings.Cut(value, "=")
		if assignment {
			value := configScalar(raw)
			switch strings.TrimSpace(key) {
			case codexEffort:
				result.Settings.Effort = agentmodel.Effort(value)
			case codexTier:
				switch value {
				case "fast", "priority":
					tier = agentmodel.FastOn
				case "standard", "default":
					tier = agentmodel.FastOff
				default:
					result.Args = append(result.Args, args[:size]...)
				}
			case codexFastFeature:
				if flag, err := strconv.ParseBool(value); err == nil {
					feature = agentmodel.FastFromBool(flag)
				} else {
					result.Args = append(result.Args, args[:size]...)
				}
			default:
				result.Args = append(result.Args, args[:size]...)
			}
			args = args[size:]
			continue
		}
		if value, size := optionValue(args, "--enable", "--disable"); value == "fast_mode" && size > 0 {
			feature = agentmodel.FastFromBool(strings.HasPrefix(args[0], "--enable"))
			args = args[size:]
			continue
		}
		result.Args = append(result.Args, args[0])
		args = args[1:]
	}
	switch {
	case feature == agentmodel.FastOff || tier == agentmodel.FastOff:
		result.Settings.Fast = agentmodel.FastOff
	case tier != agentmodel.FastUnset:
		result.Settings.Fast = tier
	default:
		result.Settings.Fast = feature
	}
	return result
}

func configScalar(raw string) string {
	raw = strings.TrimSpace(raw)
	if value, err := strconv.Unquote(raw); err == nil {
		return value
	}
	return strings.Trim(raw, "'")
}

func checkCodexProfile(values agentmodel.Settings, args []string, _ map[string]string) []ProfileSettingsProblem {
	if values.Fast == agentmodel.FastUnset {
		return nil
	}
	for i, arg := range args {
		if arg == "--" {
			break
		}
		if key, _, ok := strings.Cut(codexConfigArg(args, i), "="); ok && strings.TrimSpace(key) == codexTier {
			return []ProfileSettingsProblem{{"fast", "fast conflicts with an explicit Codex service_tier argument"}}
		}
	}
	return nil
}

func expandCodexProfile(values agentmodel.Settings, args []string, env map[string]string, _ string) ([]string, map[string]string, error) {
	flags := codexModelFlags.append(nil, values)
	if values.Effort != "" {
		flags = append(flags, "-c", codexEffort+"="+strconv.Quote(string(values.Effort)))
		// Common scalar effort names use the same spelling as hand-written profiles.
		if !strings.ContainsAny(string(values.Effort), " \t\r\n\x22\x27#=[]{}") {
			flags[len(flags)-1] = codexEffort + "=" + string(values.Effort)
		}
	}
	switch values.Fast {
	case agentmodel.FastOn:
		flags = append(flags, "-c", codexTier+"=fast", "-c", codexFastFeature+"=true")
	case agentmodel.FastOff:
		flags = append(flags, "-c", codexTier+"=standard")
	}
	return slices.Concat(flags, args), env, nil
}
