package profilecheck

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/agentmodel"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/profileyaml"
	"go.yaml.in/yaml/v3"
)

// This file reads a profiles.yaml into the entries a screen shows and the
// problems a person has to fix, without stopping at the first one. The command
// line reads its first problem from here too, so a screen and `hergy validate`
// say the same sentence (r-c683).

// Entry is one profile as a file writes it: the values a screen shows, and the
// lines they stand on. Problems are the ones this entry has.
type Entry struct {
	Name          string
	Kind          string
	ModelSettings agentmodel.Settings
	Args          []string
	Env           []settings.EnvPair
	Line          int
	KindLine      int
	ArgsLine      int
	EnvLines      []int
	Problems      []settings.Problem
}

// ReadAll reads one profiles.yaml into the entries it holds and every problem
// it has, in the order the file writes them. A file that does not read at all
// (empty, broken YAML, a version hergy does not read) gives no entries and one
// file-level problem.
func ReadAll(text, path string, rules ...settings.ProfileRules) ([]Entry, []settings.Problem) {
	if strings.TrimSpace(text) == "" {
		return nil, []settings.Problem{{Sev: settings.Error, Line: 1, Text: i18n.Tf("error.file_empty", "profiles.yaml", path)}}
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return nil, []settings.Problem{{Sev: settings.Error, Line: errorLine(err, text), Text: fmt.Sprintf("%s: %s", path, profileyaml.CleanError(err))}}
	}
	if len(doc.Content) == 0 {
		return nil, []settings.Problem{{Sev: settings.Error, Line: 1, Text: i18n.Tf("error.file_empty", "profiles.yaml", path)}}
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, []settings.Problem{{Sev: settings.Error, Line: root.Line, Text: i18n.Tf("error.version_missing", "profiles.yaml", path)}}
	}

	problems := versionProblems(root, path)
	if hasError(problems) {
		return nil, problems
	}
	problems = append(problems, unknownKeys(root, path, "version", "profiles")...)
	profiles := yamlMappingValue(root, "profiles")
	if profiles == nil {
		return nil, problems
	}
	if profiles.Kind != yaml.MappingNode {
		return nil, append(problems, settings.Problem{Sev: settings.Error, Line: profiles.Line, Text: i18n.Tf("error.edit_not_mapping", path)})
	}

	var modelRules settings.ProfileRules
	if len(rules) > 0 {
		modelRules = rules[0]
	}
	entries := make([]Entry, 0, len(profiles.Content)/2)
	seen := map[string]bool{}
	for i := 0; i+1 < len(profiles.Content); i += 2 {
		key, value := profiles.Content[i], profiles.Content[i+1]
		name := strings.TrimSpace(key.Value)
		if seen[name] {
			problems = append(problems, settings.Problem{Sev: settings.Error, Field: "name", Line: key.Line, Text: i18n.Tf("error.edit_profile_twice", name)})
			continue
		}
		seen[name] = true
		entry, found := readEntry(name, key, value, path, modelRules)
		entries = append(entries, entry)
		problems = append(problems, found...)
	}
	return entries, problems
}

// versionProblems is the one check that comes before any profile: the file has
// to say the version hergy reads.
func versionProblems(root *yaml.Node, path string) []settings.Problem {
	key := yamlMappingKey(root, "version")
	if key == nil {
		return []settings.Problem{{Sev: settings.Error, Line: 1, Text: i18n.Tf("error.version_missing", "profiles.yaml", path)}}
	}
	value := yamlMappingValue(root, "version")
	number, err := strconv.Atoi(value.Value)
	if value.Kind != yaml.ScalarNode || err != nil {
		return []settings.Problem{{Sev: settings.Error, Line: key.Line, Text: i18n.Tf("error.version_missing", "profiles.yaml", path)}}
	}
	if number != 1 {
		return []settings.Problem{{Sev: settings.Error, Line: key.Line, Text: i18n.Tf("error.version_wrong", "profiles.yaml", number, path)}}
	}
	return nil
}

// unknownKeys names every key a settings file does not hold, the way the strict
// decode the command line reads with names it.
func unknownKeys(mapping *yaml.Node, path string, known ...string) []settings.Problem {
	allowed := map[string]bool{}
	for _, key := range known {
		allowed[key] = true
	}
	var out []settings.Problem
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		key := mapping.Content[i].Value
		if allowed[key] {
			continue
		}
		line := mapping.Content[i].Line
		out = append(out, settings.Problem{Sev: settings.Error, Line: line, Text: fmt.Sprintf("%s: field %s not found", path, key)})
	}
	return out
}

// readEntry reads one profile and every problem its fields have.
func readEntry(name string, key, value *yaml.Node, path string, rules settings.ProfileRules) (Entry, []settings.Problem) {
	entry := Entry{Name: name, Line: key.Line}
	label := "profiles." + name
	var problems []settings.Problem
	add := func(sev settings.Severity, field string, line int, text string) {
		problems = append(problems, settings.Problem{Sev: sev, Field: field, Line: line, Text: text})
	}
	if _, err := domainname.ParseProfileName(name); err != nil {
		add(settings.Error, "name", key.Line, i18n.Tf("error.profile_name_pattern", label))
	}
	if value.Kind != yaml.MappingNode {
		add(settings.Error, "kind", value.Line, i18n.Tf("error.not_plain_kind", label+".kind"))
		return entry, problems
	}
	problems = append(problems, unknownKeys(value, path, "kind", "args", "env", "model", "effort", "fast")...)

	kindNode := yamlMappingValue(value, "kind")
	entry.KindLine = value.Line
	if kindNode != nil {
		entry.KindLine = kindNode.Line
		if kind := readKind(kindNode); kind != "" {
			entry.Kind = kind
		} else {
			add(settings.Error, "kind", kindNode.Line, i18n.Tf("error.not_plain_kind", label+".kind"))
		}
	} else {
		add(settings.Error, "kind", value.Line, i18n.Tf("error.not_plain_kind", label+".kind"))
	}
	entry.Args, entry.ArgsLine, problems = readArgs(entry.Args, value, label, problems)
	entry.Env, entry.EnvLines, problems = readEnv(entry.Env, value, label, problems)
	for _, field := range []string{"model", "effort", "fast"} {
		node := yamlMappingValue(value, field)
		if node == nil {
			continue
		}
		var raw any
		err := node.Decode(&raw)
		if err == nil {
			err = profileyaml.SetModelSettingValue(&entry.ModelSettings, field, raw)
		}
		if err != nil {
			add(settings.Error, field, node.Line, fmt.Sprintf("%s.%s: %v", label, field, err))
		}
	}
	if entry.Kind != "" {
		for _, problem := range ModelSettingsProblems(rules, name, entry.Kind, entry.ModelSettings, entry.Args, envMap(entry.Env)) {
			node := yamlMappingValue(value, problem.Field)
			problem.Line = value.Line
			if node != nil {
				problem.Line = node.Line
			}
			problems = append(problems, problem)
		}
	}
	if entry.Kind != "" && name == entry.Kind {
		add(settings.Warning, "name", key.Line, i18n.Tf("validate.profile_named_after_kind", name))
	}
	for i, pair := range entry.Env {
		if pair.Key == settings.ActorEnv {
			add(settings.Warning, fmt.Sprintf("env.%d.key", i), entry.EnvLines[i], i18n.Tf("validate.profile_env_actor", name))
		}
	}
	entry.Problems = problems
	return entry, problems
}

// readKind is a kind a profile can run, or "" when the file wrote none hergy
// can read.
func readKind(node *yaml.Node) string {
	if node.Kind != yaml.ScalarNode || node.Tag != "!!str" || !settings.ValidAgentKind(node.Value) {
		return ""
	}
	return node.Value
}

// readArgs reads args: and the problems of its items. A value that is not a
// list is one problem, and no args.
func readArgs(args []string, body *yaml.Node, label string, problems []settings.Problem) ([]string, int, []settings.Problem) {
	key := yamlMappingKey(body, "args")
	value := yamlMappingValue(body, "args")
	if key == nil || value == nil || value.Tag == "!!null" {
		return args, 0, problems
	}
	line := key.Line
	if value.Kind != yaml.SequenceNode {
		return args, line, append(problems, settings.Problem{Sev: settings.Error, Field: "args.0", Line: line, Text: i18n.Tf("error.arg_not_string", label+".args", 0)})
	}
	for i, item := range value.Content {
		if item.Tag != "!!str" {
			problems = append(problems, settings.Problem{Sev: settings.Error, Field: fmt.Sprintf("args.%d", i), Line: item.Line, Text: i18n.Tf("error.arg_not_string", label+".args", i)})
		} else if !settings.ValidArgument(item.Value) {
			problems = append(problems, settings.Problem{Sev: settings.Error, Field: fmt.Sprintf("args.%d", i), Line: item.Line, Text: i18n.Tf("error.arg_nul", label+".args", i)})
		}
		args = append(args, item.Value)
	}
	return args, line, problems
}

// readEnv reads env: in the order the file wrote it, and the problems of its
// names and values, a name written twice included.
func readEnv(env []settings.EnvPair, body *yaml.Node, label string, problems []settings.Problem) ([]settings.EnvPair, []int, []settings.Problem) {
	key := yamlMappingKey(body, "env")
	value := yamlMappingValue(body, "env")
	if key == nil || value == nil || value.Tag == "!!null" {
		return env, nil, problems
	}
	if value.Kind != yaml.MappingNode {
		return env, []int{key.Line}, append(problems, settings.Problem{Sev: settings.Error, Field: "env.0.key", Line: key.Line, Text: i18n.Tf("error.edit_not_mapping", label+".env")})
	}
	var lines []int
	seen := map[string]bool{}
	for i := 0; i+1 < len(value.Content); i += 2 {
		name, item := value.Content[i], value.Content[i+1]
		line := name.Line
		lines = append(lines, line)
		field := fmt.Sprintf("env.%d", i/2)
		if !settings.ValidEnvName(name.Value) {
			problems = append(problems, settings.Problem{Sev: settings.Error, Field: field + ".key", Line: line, Text: i18n.Tf("error.not_variable_name", label+".env", name.Value)})
		} else if seen[name.Value] {
			problems = append(problems, settings.Problem{Sev: settings.Error, Field: field + ".key", Line: line, Text: i18n.Tf("error.env_key_twice", label, name.Value)})
		}
		seen[name.Value] = true
		if item.Tag != "!!str" {
			problems = append(problems, settings.Problem{Sev: settings.Error, Field: field + ".value", Line: item.Line, Text: i18n.Tf("error.env_not_string", label+".env", name.Value)})
		}
		env = append(env, settings.EnvPair{Key: name.Value, Value: item.Value})
	}
	return env, lines, problems
}

// CheckDraft attaches messages to the Settings diagnostics for a profile draft.
func CheckDraft(draft settings.ProfileDraft, saved []Entry, original string, rules ...settings.ProfileRules) []settings.Problem {
	nameTaken := slices.ContainsFunc(saved, func(entry Entry) bool {
		return entry.Name != original && entry.Name == draft.Name
	})
	problems := settings.ProfileDraftProblems(draft, nameTaken)
	for i, problem := range problems {
		problems[i] = settings.Problem{
			Sev: problem.Sev, Field: problem.Field, Text: i18n.Tf(problem.Key, problem.Args...),
		}
	}
	var modelRules settings.ProfileRules
	if len(rules) > 0 {
		modelRules = rules[0]
	}
	return append(problems, ModelSettingsProblems(modelRules, draft.Name, draft.Kind, draft.ModelSettings, draft.Args, envMap(draft.Env))...)
}

// ModelSettingsProblems gives file loading, validation and editing the same diagnostics.
func ModelSettingsProblems(rules settings.ProfileRules, name, kind string, model agentmodel.Settings, args []string, env map[string]string) []settings.Problem {
	if model == (agentmodel.Settings{}) {
		return nil
	}
	problems := []agentmodel.Problem{{Field: "kind", Key: "profile.model-rules-unavailable"}}
	if rules != nil {
		problems = rules.Problems(kind, model, args, env)
	}
	var out []settings.Problem
	for _, problem := range problems {
		out = append(out, settings.Problem{
			Sev: settings.Error, Field: problem.Field, Key: problem.Key, Args: problem.Args,
			Text: i18n.Tf("profile.model-field-problem", name, problem.Field, i18n.Tf(problem.Key, problem.Args...)),
		})
	}
	return out
}

func envMap(pairs []settings.EnvPair) map[string]string {
	if len(pairs) == 0 {
		return nil
	}
	env := make(map[string]string, len(pairs))
	for _, pair := range pairs {
		env[pair.Key] = pair.Value
	}
	return env
}

// hasError reports whether any problem stops the file.
func hasError(problems []settings.Problem) bool {
	for _, problem := range problems {
		if problem.Sev == settings.Error {
			return true
		}
	}
	return false
}

// errorLine is the line a YAML reading error names, or 1 when it names none.
func errorLine(err error, _ string) int {
	found := lineRE.FindStringSubmatch(err.Error())
	if len(found) < 2 {
		return 1
	}
	number, convErr := strconv.Atoi(found[1])
	if convErr != nil || number < 1 {
		return 1
	}
	return number
}

// lineRE is the "line N" a yaml.v3 error carries.
var lineRE = regexp.MustCompile(`line (\d+)`)

// yamlMappingKey is the key node a mapping writes, or nil.
func yamlMappingKey(mapping *yaml.Node, key string) *yaml.Node {
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i]
		}
	}
	return nil
}

// yamlMappingValue is the value a mapping writes for a key, or nil.
func yamlMappingValue(mapping *yaml.Node, key string) *yaml.Node {
	if keyNode := yamlMappingKey(mapping, key); keyNode != nil {
		for i := 0; i+1 < len(mapping.Content); i += 2 {
			if mapping.Content[i] == keyNode {
				return mapping.Content[i+1]
			}
		}
	}
	return nil
}
