// Package source reads files and directories and tracks versions of their contents.
package source

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/document"
)

// Layer names. Order is global -> local; local wins.
const (
	LayerGlobal = "global"
	LayerLocal  = "local"
)

// EntryDoc turns one docs/roles entry into a Doc. A relative entry is resolved
// against base.
func EntryDoc(entry, base, layer string) document.Doc {
	if !filepath.IsAbs(entry) {
		entry = filepath.Join(base, entry)
	}
	return document.Doc{Layer: layer, Path: entry}
}

// Reader reads documents named by Doc.
type Reader interface {
	Read(d document.Doc) (string, error)
	IsFile(d document.Doc) bool
	IsDir(d document.Doc) bool
	YAMLIn(d document.Doc) ([]document.Doc, error)
	MarkdownIn(d document.Doc) ([]document.Doc, error)
}

// Disk reads documents from disk.
type Disk struct{}

// Read returns the whole document as UTF-8 text.
func (Disk) Read(d document.Doc) (string, error) {
	b, err := os.ReadFile(d.Path)
	return string(b), err
}

// IsFile reports whether the Doc names an existing regular file.
func (Disk) IsFile(d document.Doc) bool {
	info, err := os.Stat(d.Path)
	return err == nil && !info.IsDir()
}

// IsDir reports whether the Doc names an existing directory.
func (Disk) IsDir(d document.Doc) bool {
	info, err := os.Stat(d.Path)
	return err == nil && info.IsDir()
}

// YAMLIn lists the *.yaml files directly inside a directory, by name. It is how
// a docs entry that names a directory is expanded.
func (Disk) YAMLIn(d document.Doc) ([]document.Doc, error) {
	return filesIn(d, ".yaml")
}

// MarkdownIn lists the *.md files directly inside a directory, by name. hergy no
// longer reads them; it is here so a directory left as Markdown can say so.
func (Disk) MarkdownIn(d document.Doc) ([]document.Doc, error) {
	return filesIn(d, ".md")
}

func filesIn(d document.Doc, ext string) ([]document.Doc, error) {
	entries, err := os.ReadDir(d.Path)
	if err != nil {
		return nil, err
	}
	var out []document.Doc
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ext) {
			continue
		}
		out = append(out, document.Doc{Layer: d.Layer, Path: filepath.Join(d.Path, entry.Name())})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}
