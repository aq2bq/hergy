// Package config reads and validates the global Settings document.
package config

import (
	"fmt"
	"os"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/projectinput"
	"github.com/aq2bq/hergy/internal/settings/profileyaml"
	"go.yaml.in/yaml/v3"
)

type rawConfig struct {
	Version  *int     `yaml:"version"`
	Lang     string   `yaml:"lang"`
	Projects []string `yaml:"projects"`
}

// Config is the global config.yaml as hergy reads it: the language the screens
// and the prompts speak, and the projects the headquarters lists (d-73fc).
type Config struct {
	Lang string
	// Projects are the paths as the file writes them: absolute, or starting at
	// ~. Use ProjectPaths to read the directories they name.
	Projects []string
	// HasProjects says the file names projects: at all. A file without it is
	// the single-project serve hergy has always had; an empty list is a
	// headquarters with nothing listed.
	HasProjects bool
}

// ReadConfig reads the global config.yaml. It is held to the same strictness as
// team.yaml: the version must be present and 1, and any unknown key is an error
// with a reason.
func ReadConfig(text, path string) (Config, error) {
	if _, err := profileyaml.ReadVersion(text, "config.yaml", path); err != nil {
		return Config{}, err
	}
	var raw rawConfig
	if err := profileyaml.StrictDecode(text, &raw); err != nil {
		return Config{}, fmt.Errorf("%s: %s", path, profileyaml.CleanError(err))
	}
	cfg := Config{Lang: raw.Lang, Projects: raw.Projects}
	cfg.HasProjects = namesProjects(text)
	return cfg, nil
}

// namesProjects reports whether the file writes a projects: key, whether or not
// the list under it has an item. The struct alone cannot tell "no key" from
// "the empty list", and the two mean different things (d-73fc).
func namesProjects(text string) bool {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil || len(doc.Content) == 0 {
		return false
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "projects" {
			return true
		}
	}
	return false
}

// ProjectPaths reads the projects: list as the directories it names: each path
// expanded (~ is the home directory), made absolute, and resolved through any
// symbolic links, in the order the file writes them, with duplicates kept once.
// present says the file names projects: at all (Config.HasProjects).
//
// A relative path is a broken setting rather than a path guessed at: it names no
// directory hergy can know, and the sentence says which entry and where the file
// is. An entry that cannot be read as a path stops the whole list, so a broken
// setting is never half served.
func (cfg Config) ProjectPaths() (paths []domainplace.Project, present bool, err error) {
	seen := map[domainplace.Project]bool{}
	for _, raw := range cfg.Projects {
		path, err := projectinput.Read(domainplace.Input(raw))
		if err != nil {
			return nil, cfg.HasProjects, err
		}
		if seen[path] {
			continue
		}
		seen[path] = true
		paths = append(paths, path)
	}
	return paths, cfg.HasProjects, nil
}

// Validate checks the global configuration file's language and project inputs.
func Validate(path string) error {
	text, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	cfg, err := ReadConfig(string(text), path)
	if err != nil {
		return err
	}
	if _, err := i18n.Resolve("", cfg.Lang); err != nil {
		return err
	}
	_, _, err = cfg.ProjectPaths()
	return err
}

// VerifyProjectEdit reads the written file back and compares its projects: list
// with the one the edit meant. A line edit that put a value on the wrong line is
// hergy's own fault, and the sentence says so before the file is written.
func VerifyProjectEdit(after []byte, want []string, display string) error {
	var doc yaml.Node
	if err := yaml.Unmarshal(after, &doc); err != nil {
		return i18n.Errorf("error.edit_yaml", display, err)
	}
	var raw rawConfig
	if err := doc.Decode(&raw); err != nil {
		return i18n.Errorf("error.edit_yaml", display, err)
	}
	if len(raw.Projects) != len(want) {
		return i18n.Errorf("error.edit_shape", display, "projects")
	}
	for i := range want {
		if raw.Projects[i] != want[i] {
			return i18n.Errorf("error.edit_shape", display, "projects")
		}
	}
	return nil
}
