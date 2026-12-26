// Package scaffold holds the starter team template hergy new writes out: a two-member
// team template and the agreements between them, in each language, embedded in the
// binary. The files are written unchanged; after that the user owns them.
package scaffold

import (
	"embed"
	"io/fs"
)

//go:embed files
var embedded embed.FS

// Fallback is the scaffold used when a language has none. It mirrors the
// language fallback of the CLI.
const Fallback = "en"

// Names are the files a starter team template has, in the order hergy new writes them.
var Names = []string{"team.yaml", "agreement.md"}

// RoleNames are the role documents the starter team template's members read. They are not
// the team template's own files: a role document lives once per layer, at
// <layer>/roles/<role>.md (K5), so hergy new writes them there only when
// neither place holds a role document, and the team template screen only when the person
// presses the starter-roles button (r-54b8).
var RoleNames = []string{"lead.md", "builder.md"}

// The profile the starter team template's members name, and the engine it picks. hergy
// new writes it into the layer's profiles.yaml when that layer cannot already
// resolve the name, so a starter team template boots as it is (I7). The name says what
// the profile picks, not the kind it happens to run.
const (
	ProfileName = "claude-default"
	ProfileKind = "claude"
)

// DescriptionPlaceholder is the description line the starter team template's team.yaml
// writes, in each language. It is an example, not a description: a template
// that still writes it has not said which case its team template is meant for, so hergy
// validate warns about it (d-3cae). It is kept in step with
// files/<lang>/team.yaml by a test.
var DescriptionPlaceholder = map[string]string{
	Fallback: "which case this team template is meant for, in one line",
	"ja":     "このチームテンプレートが想定するケースを 1 行で",
}

// IsPlaceholderDescription reports whether a description is still a starter
// example, in any language: a template carried from another language still
// has not said which case its team template is meant for.
func IsPlaceholderDescription(description string) bool {
	// Recognize examples written by earlier releases.
	switch description {
	case "which case this team is meant for, in one line", "このチームが想定するケースを 1 行で":
		return true
	}
	for _, example := range DescriptionPlaceholder {
		if description == example {
			return true
		}
	}
	return false
}

// File is one file of a starter team: its path inside the team template directory, and
// its contents.
type File struct {
	Path string
	Data []byte
}

// Template returns the starter files for a language, in the order they are written.
// A language with no scaffold falls back to English. The files are written
// unchanged; the member names in team.yaml are the short member names (lead, builder),
// and hergy adds the team template name when it boots them.
func Template(lang string) ([]File, error) {
	root := root(lang)
	files := make([]File, 0, len(Names))
	for _, name := range Names {
		data, err := embedded.ReadFile(root + "/" + name)
		if err != nil {
			return nil, err
		}
		files = append(files, File{Path: name, Data: data})
	}
	return files, nil
}

// Roles returns the starter team template's role documents for a language, in the order
// they are written. Path is the file's name under the layer's roles/ directory:
// a role document is the layer's, not the team template's (K5). hergy new leaves one that
// is already there alone, so this only says what the starter team template reads.
func Roles(lang string) ([]File, error) {
	root := root(lang)
	files := make([]File, 0, len(RoleNames))
	for _, name := range RoleNames {
		data, err := embedded.ReadFile(root + "/roles/" + name)
		if err != nil {
			return nil, err
		}
		files = append(files, File{Path: name, Data: data})
	}
	return files, nil
}

// root is where a language's files are, with English as the fallback.
func root(lang string) string {
	dir := "files/" + lang
	if _, err := fs.Stat(embedded, dir); err != nil {
		dir = "files/" + Fallback
	}
	return dir
}
