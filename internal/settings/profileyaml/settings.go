package profileyaml

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/aq2bq/hergy/internal/i18n"
	"go.yaml.in/yaml/v3"
)

// The reading every settings YAML shares. A settings file carries a format
// version first, and every key it writes has to be one hergy knows: the version
// is checked before an unknown key is reported, so a file from another version
// says so instead of listing the keys it does not know.

// ReadVersion decodes only the version, so a missing or wrong version is
// reported before any unknown-key complaint. what names the file in the message
// ("team.yaml"), and path is where it was.
func ReadVersion(text, what, path string) (int, error) {
	return readVersion(yaml.NewDecoder(strings.NewReader(text)).Decode, what, path)
}

// ReadVersionNode uses the same version decoder on an already parsed YAML node.
func ReadVersionNode(node *yaml.Node, what, path string) (int, error) {
	return readVersion(node.Decode, what, path)
}

func readVersion(decode func(any) error, what, path string) (int, error) {
	var only struct {
		Version *int `yaml:"version"`
	}
	if err := decode(&only); err != nil {
		if errors.Is(err, io.EOF) {
			return 0, i18n.Errorf("error.file_empty", what, path)
		}
		return 0, fmt.Errorf("%s: %s", path, CleanError(err))
	}
	if err := CheckVersion(only.Version, what, path); err != nil {
		return 0, err
	}
	return *only.Version, nil
}

// StrictDecode reads a settings file into out, refusing a key out does not have.
func StrictDecode(text string, out any) error {
	dec := yaml.NewDecoder(strings.NewReader(text))
	dec.KnownFields(true)
	return dec.Decode(out)
}

// CheckVersion holds a settings file to the one version this build reads.
func CheckVersion(version *int, what, path string) error {
	if version == nil {
		return i18n.Errorf("error.version_missing", what, path)
	}
	if *version != 1 {
		return i18n.Errorf("error.version_wrong", what, *version, path)
	}
	return nil
}

// CleanError describes YAML type errors in terms of the values settings accept.
func CleanError(err error) string {
	typeErr, ok := errors.AsType[*yaml.TypeError](err)
	if !ok {
		return strings.TrimSpace(err.Error())
	}
	var lines []string
	for _, line := range typeErr.Errors {
		lines = append(lines, cleanTypeError(line))
	}
	return (&yaml.TypeError{Errors: lines}).Error()
}

func cleanTypeError(line string) string {
	location, details, ok := strings.Cut(line, ": ")
	if !ok {
		return line
	}
	if strings.HasPrefix(details, "field ") {
		field, _, ok := strings.Cut(details, " not found in type ")
		if ok {
			hint := ""
			if field == "field profiles" {
				hint = i18n.T("error.profiles_moved")
			}
			return location + ": " + field + " not found" + hint
		}
	}
	if strings.HasPrefix(details, "cannot unmarshal ") {
		if into := strings.LastIndex(details, " into "); into >= 0 {
			target := details[into+len(" into "):]
			return location + ": " + i18n.T(yamlValueHint(target))
		}
	}
	return line
}

func yamlValueHint(target string) string {
	target = strings.TrimLeft(target, "*")
	_, name, _ := strings.Cut(target, ".")
	switch {
	case strings.HasPrefix(target, "[]"):
		return "error.yaml_expected_list"
	case strings.HasPrefix(target, "map[") || strings.HasPrefix(target, "struct {") || strings.HasPrefix(name, "raw"):
		// Named raw settings types represent mappings.
		return "error.yaml_expected_mapping"
	}
	switch target {
	case "int":
		return "error.yaml_expected_integer"
	case "bool":
		return "error.yaml_expected_boolean"
	case "string":
		return "error.yaml_expected_text"
	default:
		return "error.yaml_expected_value"
	}
}
