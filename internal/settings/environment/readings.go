package environment

import (
	"errors"
	"io/fs"
	"sync"

	"github.com/aq2bq/hergy/internal/domain/document"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/settings/config"
	"github.com/aq2bq/hergy/internal/source"
)

// Readings caches project environments and the configured list for one serve.
type Readings struct {
	envMu sync.Mutex
	envs  map[domainplace.Project]Env

	projectsMu sync.Mutex
	projects   *projectReading
}

// ProjectReading is the Settings environment and catalog for one listed project.
type ProjectReading struct {
	Env Env
	Cat *catalog.Catalog
}

// ProjectList is one reading of config.yaml and the catalogs it makes reachable.
type ProjectList struct {
	Paths    []domainplace.Project
	Present  bool
	Err      error
	Projects []ProjectReading
}

type projectReading struct {
	text    string
	missing bool
	ProjectList
}

// At resolves a project on first use. The global Settings location comes from base.
func (r *Readings) At(base Env, want domainplace.Project) (Env, error) {
	r.envMu.Lock()
	defer r.envMu.Unlock()
	if env, ok := r.envs[want]; ok {
		return env, nil
	}
	env, err := base.AtProject(want)
	if err != nil {
		return Env{}, err
	}
	if r.envs == nil {
		r.envs = make(map[domainplace.Project]Env)
	}
	r.envs[want] = env
	return env, nil
}

// Projects returns the configured project paths, in file order. An absent projects
// key and an explicitly empty list are distinct.
func (r *Readings) Projects(base Env, reader source.Reader) ProjectList {
	r.projectsMu.Lock()
	defer r.projectsMu.Unlock()
	path := base.ConfigPath()
	text, err := reader.Read(document.Doc{Path: path})
	missing := errors.Is(err, fs.ErrNotExist)
	if err != nil && !missing {
		return ProjectList{Err: err, Projects: []ProjectReading{{Env: base, Cat: base.Catalog(reader)}}}
	}
	known := r.projects
	if known == nil || known.text != text || known.missing != missing {
		known = &projectReading{text: text, missing: missing}
		if !missing {
			cfg, err := config.ReadConfig(text, base.Display(path))
			known.Err = err
			if err == nil {
				known.Paths, known.Present, known.Err = cfg.ProjectPaths()
			}
		}
		if known.Err != nil || !known.Present {
			known.Projects = []ProjectReading{{Env: base, Cat: base.Catalog(reader)}}
		} else {
			for _, path := range known.Paths {
				if env, err := r.At(base, path); err == nil {
					known.Projects = append(known.Projects, ProjectReading{Env: env, Cat: env.Catalog(reader)})
				}
			}
		}
		r.projects = known
	}
	return known.ProjectList
}
