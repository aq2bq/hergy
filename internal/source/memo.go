package source

import (
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/aq2bq/hergy/internal/domain/document"
)

// Memo keeps a document's text under the identity and version of its opened file.
// Each read opens the current path so a removed or unreadable file cannot return
// its old text. One Memo is safe for every project's concurrent readers.
type Memo struct {
	mu    sync.Mutex
	files map[string]memoFile
	dirs  map[string]memoDir
	// reads and lists are the times a file was opened and a directory listed,
	// and hits the times a held version answered instead. A test counts them.
	reads, lists, hits int
}

type memoFile struct {
	info os.FileInfo
	text string
}

type memoDir struct {
	mod   int64
	names []string
}

// NewMemo is an empty reading.
func NewMemo() *Memo {
	return &Memo{files: map[string]memoFile{}, dirs: map[string]memoDir{}}
}

// Read returns this version's text, checking the opened file's identity.
func (m *Memo) Read(d document.Doc) (string, error) {
	file, err := os.Open(d.Path)
	if err != nil {
		m.mu.Lock()
		delete(m.files, d.Path)
		m.mu.Unlock()
		return "", err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if cached, ok := m.files[d.Path]; ok && SameVersion(info, cached.info) {
		m.hits++
		return cached.text, nil
	}
	m.reads++
	data, err := io.ReadAll(file)
	if err != nil {
		return "", err
	}
	text := string(data)
	m.files[d.Path] = memoFile{info: info, text: text}
	return text, nil
}

// IsFile reports whether the document names a regular file, asking the disk
// rather than a held copy: a file made or taken away is there on this answer.
func (m *Memo) IsFile(d document.Doc) bool {
	info, err := os.Stat(d.Path)
	return err == nil && !info.IsDir()
}

// IsDir reports whether the document names a directory.
func (m *Memo) IsDir(d document.Doc) bool {
	info, err := os.Stat(d.Path)
	return err == nil && info.IsDir()
}

// YAMLIn lists the *.yaml files directly inside a directory, by name.
func (m *Memo) YAMLIn(d document.Doc) ([]document.Doc, error) {
	return m.filesIn(d, ".yaml")
}

// MarkdownIn lists the *.md files directly inside a directory, by name.
func (m *Memo) MarkdownIn(d document.Doc) ([]document.Doc, error) {
	return m.filesIn(d, ".md")
}

// filesIn lists one directory's files of an extension, under the directory's
// own version: a file added or taken away moves it, and a file whose text
// changed does not (its name did not move).
func (m *Memo) filesIn(d document.Doc, ext string) ([]document.Doc, error) {
	info, err := os.Stat(d.Path)
	if err != nil {
		return nil, err
	}
	mod := info.ModTime().UnixNano()
	key := d.Path + "|" + ext
	m.mu.Lock()
	cached, ok := m.dirs[key]
	m.mu.Unlock()
	if ok && cached.mod == mod {
		return docsOf(cached.names, d), nil
	}
	m.mu.Lock()
	m.lists++
	m.mu.Unlock()
	entries, err := os.ReadDir(d.Path)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ext) {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	m.mu.Lock()
	m.dirs[key] = memoDir{mod: mod, names: names}
	m.mu.Unlock()
	return docsOf(names, d), nil
}

// docsOf is one directory's names as documents.
func docsOf(names []string, d document.Doc) []document.Doc {
	out := make([]document.Doc, 0, len(names))
	for _, name := range names {
		out = append(out, document.Doc{Layer: d.Layer, Path: filepath.Join(d.Path, name)})
	}
	return out
}

// Stats is what a test counts: files opened, directories listed, and versions
// answered from the held copy.
func (m *Memo) Stats() (reads, lists, hits int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.reads, m.lists, m.hits
}

// ResetStats forgets the counts, not the held versions.
func (m *Memo) ResetStats() {
	m.mu.Lock()
	m.reads, m.lists, m.hits = 0, 0, 0
	m.mu.Unlock()
}
