// Package projectinput reads configuration and HTTP project-path input. It
// preserves the accepted input grammar and translated errors outside the model.
package projectinput

import (
	"os"
	"path/filepath"
	"strings"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
)

// PathIssue identifies why a project path is refused before reading the disk.
type PathIssue uint8

const (
	// PathOK accepts an absolute path or one starting at the home directory.
	PathOK PathIssue = iota
	// PathEmpty means no path was entered.
	PathEmpty
	// PathRelative means the path does not specify its starting directory.
	PathRelative
)

// Check trims user input and checks its syntax without resolving the path.
func Check(input domainplace.Input) (string, PathIssue) {
	text := strings.TrimSpace(string(input))
	switch {
	case text == "":
		return text, PathEmpty
	case text == "~", strings.HasPrefix(text, "~/"), filepath.IsAbs(text):
		return text, PathOK
	default:
		return text, PathRelative
	}
}

// Read reads one projects: entry as the directory it names: ~ and
// ~/ are the home directory, a relative path is refused, and the path is made
// absolute and resolved through symbolic links when it is there.
func Read(input domainplace.Input) (domainplace.Project, error) {
	text, problem := Check(input)
	switch problem {
	case PathOK:
	case PathEmpty:
		return domainplace.Project{}, i18n.Errorf("error.project_path_empty")
	case PathRelative:
		return domainplace.Project{}, i18n.Errorf("error.project_path_relative", string(input))
	}
	if text == "~" || strings.HasPrefix(text, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return domainplace.Project{}, err
		}
		text = filepath.Join(home, strings.TrimPrefix(text, "~"))
	}
	if !filepath.IsAbs(text) {
		return domainplace.Project{}, i18n.Errorf("error.project_path_relative", string(input))
	}
	return domainplace.NewProject(text)
}
