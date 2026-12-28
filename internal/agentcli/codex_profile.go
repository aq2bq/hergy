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
	constraints: "A `fast` key conflicts with `service_tier` in `args`. `fast: true` also conflicts with `features.fast_mode` in `args` or `--disable fast_mode`.",
	catalog:     modelCatalog{command: []string{"codex", "debug", "models"}, parse: codexModelChoices},
	fields:      ProfileFields{Model: true, Effort: true, Fast: true, FastByModel: true},
	read:        readCodexProfile,
	expand:      expandCodexProfile,
	check:       checkCodexProfile,
}

func readCodexProfile(_ agentmodel.Settings, args []string, env map[string]string) LegacyProfileSettings {
	result := LegacyProfileSettings{Env: env}
	var tier, feature agentmodel.Fast
	var tierArgs, featureArgs [][2]int
	remember := func(locations *[][2]int, args []string) {
		start := len(result.Args)
		result.Args = append(result.Args, args...)
		*locations = append(*locations, [2]int{start, len(result.Args)})
	}
	for len(args) > 0 {
		if args[0] == "--" {
			result.Args = append(result.Args, args...)
			break
		}
		if size := codexModelFlags.read(&result, args); size > 0 {
			args = args[size:]
			continue
		}
		value, size := optionValue(args, "-c", "--config")
		key, raw, assignment := strings.Cut(value, "=")
		if assignment {
			value := configScalar(raw)
			switch strings.TrimSpace(key) {
			case codexEffort:
				result.effortOption = true
				if value == "" {
					result.Args = append(result.Args, args[:size]...)
				} else {
					result.Settings.Effort = agentmodel.Effort(value)
				}
			case codexTier:
				switch value {
				case "fast", "priority":
					tier = agentmodel.FastOn
				case "standard", "default":
					tier = agentmodel.FastOff
				default:
					tier = agentmodel.FastUnset
				}
				remember(&tierArgs, args[:size])
			case codexFastFeature:
				switch strings.TrimSpace(raw) {
				case "true":
					feature = agentmodel.FastOn
				case "false":
					feature = agentmodel.FastOff
				default:
					feature = agentmodel.FastUnset
				}
				remember(&featureArgs, args[:size])
			default:
				result.Args = append(result.Args, args[:size]...)
			}
			args = args[size:]
			continue
		}
		if value, size := optionValue(args, "--enable", "--disable"); value == "fast_mode" && size > 0 {
			feature = agentmodel.FastFromBool(strings.HasPrefix(args[0], "--enable"))
			remember(&featureArgs, args[:size])
			args = args[size:]
			continue
		}
		result.Args = append(result.Args, args[0])
		args = args[1:]
	}
	if len(tierArgs) == 1 {
		remove := tierArgs
		switch {
		case tier == agentmodel.FastOff:
			result.Settings.Fast = tier
		case tier == agentmodel.FastOn && feature == agentmodel.FastOn && len(featureArgs) == 1:
			result.Settings.Fast = tier
			remove = append(remove, featureArgs...)
		default:
			return result
		}
		slices.SortFunc(remove, func(a, b [2]int) int { return b[0] - a[0] })
		for _, span := range remove {
			result.Args = slices.Delete(result.Args, span[0], span[1])
		}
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

func checkCodexProfile(values agentmodel.Settings, args []string, _ map[string]string) []agentmodel.Problem {
	if values.Fast == agentmodel.FastUnset {
		return nil
	}
	for i, arg := range args {
		if arg == "--" {
			break
		}
		key, _, ok := strings.Cut(codexConfigArg(args, i), "=")
		key = strings.TrimSpace(key)
		feature, _ := optionValue(args[i:], "--enable", "--disable")
		if ok && key == codexTier || values.Fast == agentmodel.FastOn &&
			(feature == "fast_mode" && strings.HasPrefix(arg, "--disable") || ok && key == codexFastFeature) {
			return []agentmodel.Problem{duplicateModelProblem("fast")}
		}
	}
	return nil
}

func expandCodexProfile(values agentmodel.Settings, args []string, env map[string]string) ([]string, map[string]string, error) {
	flags := codexModelFlags.append(nil, values)
	if values.Effort != "" {
		flags = append(flags, "-c", codexEffort+"="+strconv.Quote(string(values.Effort)))
		// Common scalar effort names use the same spelling as hand-written profiles.
		if !strings.ContainsAny(string(values.Effort), " \t\r\n\x22\x27#=[]{}") {
			flags[len(flags)-1] = codexEffort + "=" + string(values.Effort)
		}
	}
	switch values.Fast {
	case agentmodel.FastUnset:
	case agentmodel.FastOn:
		flags = append(flags, "-c", codexTier+"=fast", "-c", codexFastFeature+"=true")
	case agentmodel.FastOff:
		flags = append(flags, "-c", codexTier+"=standard")
	}
	return slices.Concat(flags, args), env, nil
}
