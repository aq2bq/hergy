package ops

import (
	"errors"
	"io/fs"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/ops/internal/team"
	"github.com/aq2bq/hergy/internal/source"
)

type serveProjects struct {
	text    string
	missing bool
	paths   []domainplace.Project
	present bool
	views   []ProjectView
	err     error
}

func (a *Reader) projectViews() []ProjectView { return a.projectIndex().views }

func (a *Reader) projectIndex() *serveProjects {
	a.projectsMu.Lock()
	defer a.projectsMu.Unlock()
	reader := a.fileReader()
	path := a.env.ConfigPath()
	text, err := reader.Read(source.Doc{Path: path})
	missing := errors.Is(err, fs.ErrNotExist)
	if err != nil && !missing {
		return &serveProjects{err: err, views: []ProjectView{projectViewOf(a.env, reader)}}
	}
	if known := a.projects; known != nil && known.text == text && known.missing == missing {
		return known
	}
	next := &serveProjects{text: text, missing: missing}
	if !missing {
		cfg, err := team.ReadConfig(text, a.env.Display(path))
		next.err = err
		if err == nil {
			next.paths, next.present, next.err = a.env.ProjectPaths(cfg)
		}
	}
	if next.err != nil || !next.present {
		next.views = []ProjectView{projectViewOf(a.env, reader)}
	} else {
		next.views = projectViewsAt(next.paths, reader, a.envAt)
	}
	a.projects = next
	return next
}
