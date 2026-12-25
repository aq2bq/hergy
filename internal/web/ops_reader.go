package web

import (
	"context"
	"errors"
	"net/http"

	"github.com/aq2bq/hergy/internal/app"
	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/display/hqprogress"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/settings/catalog"
)

// ServeOps serves operation readings for one Web UI lifetime.
func ServeOps(ctx context.Context, cat *catalog.Catalog, in app.ReaderInput, port int, ready func(string)) error {
	in.Context = ctx
	in.Launches = &hqprogress.Store{}
	read := app.NewReader(in)
	defer read.Close()
	server, err := New(cat, &opsReader{read: read})
	if err != nil {
		return err
	}
	return server.Serve(ctx, port, ready)
}

type opsReader struct{ read *app.Reader }

func (r *opsReader) List(ctx context.Context) display.ActivityList { return r.read.List(ctx) }

func (r *opsReader) Board(ctx context.Context) display.ActivityList { return r.read.Board(ctx) }
func (r *opsReader) One(ctx context.Context, name string) (display.ActivityDoc, bool) {
	return r.read.One(ctx, name)
}
func (r *opsReader) StopTargets(name string) ([]string, int, bool) { return r.read.DownTargets(name) }
func (r *opsReader) FocusMember(team, member string) error {
	return dtoReadError(r.read.FocusMember(team, member))
}
func (r *opsReader) Apply(ctx context.Context) ApplyList { return ApplyDTO(r.read.Apply(ctx)) }
func (r *opsReader) ApplyCount(ctx context.Context) int  { return r.read.ApplyCount(ctx) }
func (r *opsReader) ApplyMembers(names []string) (hqprogress.Launch, error) {
	v, e := r.read.ApplyMembers(names)
	return v, dtoReadError(e)
}
func (r *opsReader) Projects(ctx context.Context) (display.HQProjects, error) {
	v, e := r.read.Projects(ctx)
	return v, dtoReadError(e)
}
func (r *opsReader) AddProject(path string, at int) (display.HQProjects, error) {
	v, e := r.read.AddProject(path, at)
	return v, dtoReadError(e)
}
func (r *opsReader) RemoveProject(path string) (display.HQProjects, int, error) {
	v, i, e := r.read.RemoveProject(path)
	return v, i, dtoReadError(e)
}
func (r *opsReader) Running(ctx context.Context) display.HQRunning { return r.read.Running(ctx) }
func (r *opsReader) Workspaces(ctx context.Context) display.HQWorkspaces {
	return r.read.Workspaces(ctx)
}
func (r *opsReader) LaunchOptions(project domainplace.Input, definition, place string) (display.HQLaunchOptions, error) {
	v, e := r.read.LaunchOptions(project, definition, place)
	return v, dtoReadError(e)
}
func (r *opsReader) StartLaunch(in display.HQLaunchIn) (hqprogress.Launch, error) {
	v, e := r.read.StartLaunch(in)
	return v, dtoReadError(e)
}
func (r *opsReader) LaunchState(id string) (hqprogress.Launch, bool) {
	return r.read.LaunchState(id)
}
func (r *opsReader) CancelLaunch(id string) (hqprogress.Launch, bool) {
	return r.read.CancelLaunch(id)
}
func (r *opsReader) Stop(name string) (display.HQDown, error) {
	v, e := r.read.Down(name)
	return v, dtoReadError(e)
}
func (r *opsReader) ProjectCatalog(path domainplace.Project) (*catalog.Catalog, error) {
	v, e := r.read.ProjectCatalog(path)
	return v, dtoReadError(e)
}
func (r *opsReader) GlobalCatalog() *catalog.Catalog { return r.read.GlobalCatalog() }
func (r *opsReader) CheckDefinitionRename(path domainplace.Project) error {
	return dtoReadError(r.read.CheckDefinitionRename(path))
}
func (r *opsReader) PromptRuns(project domainplace.Project, definition, place string) ([]display.PromptRun, error) {
	v, e := r.read.PromptRuns(project, definition, place)
	return v, dtoReadError(e)
}
func (r *opsReader) PromptHistory(project domainplace.Project, definition, place, member, running string) (display.PromptHistory, error) {
	v, e := r.read.PromptHistory(project, definition, place, member, running)
	return v, dtoReadError(e)
}
func dtoReadError(err error) error {
	if err == nil {
		return nil
	}
	if e, ok := errors.AsType[*display.HQError](err); ok {
		return e
	}
	return &display.HQError{Status: http.StatusInternalServerError, Text: err.Error()}
}

// ReadAdapter is the HTTP-facing interface implemented by the operations reader.
type ReadAdapter interface {
	Activity
	HQ
	Applier
	PromptReader
	CatalogProvider
	FocusMember(team, member string) error
	CheckDefinitionRename(domainplace.Project) error
}
