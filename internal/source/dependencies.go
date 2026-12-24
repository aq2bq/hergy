package source

import (
	"errors"
	"io/fs"
	"os"

	"github.com/aq2bq/hergy/internal/domain/document"
)

type fileDependency struct {
	info     os.FileInfo
	readable bool
}

// Dependencies records the file and directory versions consulted by one build.
type Dependencies struct {
	Reader
	files  map[string]fileDependency
	failed bool
}

// Track reads through reader while recording which disk paths the build used.
func Track(reader Reader) *Dependencies {
	return &Dependencies{Reader: reader, files: make(map[string]fileDependency)}
}

func (d *Dependencies) record(doc document.Doc, readable bool) {
	dep, ok := d.files[doc.Path]
	if !ok {
		info, err := os.Stat(doc.Path)
		d.failed = d.failed || (err != nil && !errors.Is(err, fs.ErrNotExist))
		dep.info = info
	}
	dep.readable = dep.readable || readable
	d.files[doc.Path] = dep
}

// Read records the file and delegates the read.
func (d *Dependencies) Read(doc document.Doc) (string, error) {
	d.record(doc, true)
	text, err := d.Reader.Read(doc)
	d.failed = d.failed || (err != nil && !errors.Is(err, fs.ErrNotExist))
	return text, err
}

// IsFile records a path inspected during file selection.
func (d *Dependencies) IsFile(doc document.Doc) bool {
	d.record(doc, false)
	return d.Reader.IsFile(doc)
}

// IsDir records a path inspected during directory selection.
func (d *Dependencies) IsDir(doc document.Doc) bool {
	d.record(doc, false)
	return d.Reader.IsDir(doc)
}

// YAMLIn records the directory that supplied the document names.
func (d *Dependencies) YAMLIn(doc document.Doc) ([]document.Doc, error) {
	d.record(doc, true)
	docs, err := d.Reader.YAMLIn(doc)
	d.failed = d.failed || (err != nil && !errors.Is(err, fs.ErrNotExist))
	return docs, err
}

// MarkdownIn records the directory that supplied the legacy document names.
func (d *Dependencies) MarkdownIn(doc document.Doc) ([]document.Doc, error) {
	d.record(doc, true)
	docs, err := d.Reader.MarkdownIn(doc)
	d.failed = d.failed || (err != nil && !errors.Is(err, fs.ErrNotExist))
	return docs, err
}

// ReadDir records the native directory listing used to discover settings.
func (d *Dependencies) ReadDir(path string) ([]os.DirEntry, error) {
	d.record(document.Doc{Path: path}, true)
	entries, err := os.ReadDir(path)
	d.failed = d.failed || (err != nil && !errors.Is(err, fs.ErrNotExist))
	return entries, err
}

// Stat records the target of a directory entry, including symlink targets.
func (d *Dependencies) Stat(path string) (os.FileInfo, error) {
	info, err := os.Stat(path)
	if _, ok := d.files[path]; !ok {
		d.files[path] = fileDependency{info: info}
	}
	d.failed = d.failed || (err != nil && !errors.Is(err, fs.ErrNotExist))
	return info, err
}

type fileCheck struct {
	info   os.FileInfo
	err    error
	opened bool
}

// FileChecks shares checks for files used by several builds in one request.
type FileChecks map[string]fileCheck

// Current checks that these dependencies still name the same readable inputs.
func (d *Dependencies) Current(checks FileChecks) bool {
	if d == nil || d.failed {
		return false
	}
	for path, dep := range d.files {
		check, ok := checks[path]
		needOpen := dep.readable && dep.info != nil
		if !ok || (needOpen && !check.opened && check.err == nil) {
			check = inspectFile(path, needOpen)
			checks[path] = check
		}
		if dep.info == nil {
			if !errors.Is(check.err, fs.ErrNotExist) {
				return false
			}
		} else if check.err != nil || !SameVersion(dep.info, check.info) {
			return false
		}
	}
	return true
}

func inspectFile(path string, open bool) fileCheck {
	if !open {
		info, err := os.Stat(path)
		return fileCheck{info: info, err: err}
	}
	file, err := os.Open(path)
	if err != nil {
		return fileCheck{err: err, opened: true}
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	return fileCheck{info: info, err: err, opened: true}
}
