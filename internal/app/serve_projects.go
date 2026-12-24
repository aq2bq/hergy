package app

import (
	"path/filepath"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
)

type serveProjects struct {
	paths   []domainplace.Project
	present bool
	views   []ProjectView
	err     error
}

func (a *Reader) projectViews() []ProjectView { return a.projectIndex().views }

func (a *Reader) projectIndex() serveProjects {
	config := a.settings.Projects(a.env, a.fileReader())
	views := make([]ProjectView, 0, len(config.Projects))
	for _, project := range config.Projects {
		root := project.Env.ProjectRoot
		views = append(views, ProjectView{Path: root, Name: filepath.Base(root.String()), Env: project.Env, Cat: project.Cat})
	}
	return serveProjects{paths: config.Paths, present: config.Present, err: config.Err, views: nameProjects(views)}
}
