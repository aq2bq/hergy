package catalog

import (
	"errors"
	"io/fs"
	"os"
	"sync"

	"github.com/aq2bq/hergy/internal/domain/document"
	"github.com/aq2bq/hergy/internal/source"
)

// FileObservation shares the first observations of settings paths across the
// catalog views used by one check. The zero value starts a new observation.
type FileObservation struct {
	mu      sync.Mutex
	present map[string]bool
	reads   map[string]fileRead
	stats   map[string]fileStat
	dirs    map[string]directoryRead
}

// View returns a catalog with the same layers and the observation's file reads.
func (o *FileObservation) View(c *Catalog) *Catalog {
	if c == nil {
		return nil
	}
	out := *c
	out.observation = o
	out.reader = &checkFiles{Reader: c.reader, observation: o}
	return &out
}

type fileRead struct {
	text string
	err  error
}

type fileStat struct {
	info os.FileInfo
	err  error
}

type directoryRead struct {
	entries []os.DirEntry
	err     error
}

func (o *FileObservation) stat(path string, stat func(string) (os.FileInfo, error)) (os.FileInfo, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.stats == nil {
		o.stats = map[string]fileStat{}
	}
	result, known := o.stats[path]
	if !known {
		result.info, result.err = stat(path)
		o.stats[path] = result
	}
	return result.info, result.err
}

func (o *FileObservation) readDir(path string, read func(string) ([]os.DirEntry, error)) ([]os.DirEntry, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.dirs == nil {
		o.dirs = map[string]directoryRead{}
	}
	result, known := o.dirs[path]
	if !known {
		result.entries, result.err = read(path)
		o.dirs[path] = result
	}
	return result.entries, result.err
}

type checkFiles struct {
	source.Reader
	observation *FileObservation
}

func (r *checkFiles) IsFile(doc document.Doc) bool {
	o := r.observation
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.present == nil {
		o.present = map[string]bool{}
	}
	present, known := o.present[doc.Path]
	if !known {
		present = r.Reader.IsFile(doc)
		o.present[doc.Path] = present
	}
	return present
}

func (r *checkFiles) Read(doc document.Doc) (string, error) {
	o := r.observation
	o.mu.Lock()
	defer o.mu.Unlock()
	present, known := o.present[doc.Path]
	if known && !present {
		return "", fs.ErrNotExist
	}
	if o.reads == nil {
		o.reads = map[string]fileRead{}
	}
	read, cached := o.reads[doc.Path]
	if !cached {
		read.text, read.err = r.Reader.Read(doc)
		o.reads[doc.Path] = read
		if !known && (read.err == nil || errors.Is(read.err, fs.ErrNotExist)) {
			if o.present == nil {
				o.present = map[string]bool{}
			}
			o.present[doc.Path] = read.err == nil
		}
	}
	return read.text, read.err
}
