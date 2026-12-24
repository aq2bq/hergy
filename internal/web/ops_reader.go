package web

import (
	"context"
	"errors"
	"net/http"

	"github.com/aq2bq/hergy/internal/display"

	"github.com/aq2bq/hergy/internal/app"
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

func (r *opsReader) List(ctx context.Context) ActivityList { return dtoActivityList(r.read.List(ctx)) }
func (r *opsReader) One(ctx context.Context, name string) (ActivityDoc, bool) {
	v, ok := r.read.One(ctx, name)
	return dtoActivityDoc(v), ok
}
func (r *opsReader) StopTargets(name string) ([]string, int, bool) { return r.read.DownTargets(name) }
func (r *opsReader) FocusMember(team, member string) error {
	return dtoReadError(r.read.FocusMember(team, member))
}
func (r *opsReader) Apply(ctx context.Context) ApplyList { return ApplyDTO(r.read.Apply(ctx)) }
func (r *opsReader) ApplyCount(ctx context.Context) int  { return r.read.ApplyCount(ctx) }
func (r *opsReader) ApplyMembers(names []string) (HQLaunch, error) {
	v, e := r.read.ApplyMembers(names)
	return dtoHQLaunch(v), dtoReadError(e)
}
func (r *opsReader) Projects(ctx context.Context) (HQProjects, error) {
	v, e := r.read.Projects(ctx)
	return dtoHQProjects(v), dtoReadError(e)
}
func (r *opsReader) AddProject(path string, at int) (HQProjects, error) {
	v, e := r.read.AddProject(path, at)
	return dtoHQProjects(v), dtoReadError(e)
}
func (r *opsReader) RemoveProject(path string) (HQProjects, int, error) {
	v, i, e := r.read.RemoveProject(path)
	return dtoHQProjects(v), i, dtoReadError(e)
}
func (r *opsReader) Running(ctx context.Context) HQRunning { return dtoHQRunning(r.read.Running(ctx)) }
func (r *opsReader) Workspaces(ctx context.Context) HQWorkspaces {
	return dtoHQWorkspaces(r.read.Workspaces(ctx))
}
func (r *opsReader) LaunchOptions(project domainplace.Input, definition, place string) (HQLaunchOptions, error) {
	v, e := r.read.LaunchOptions(project, definition, place)
	return dtoHQLaunchOptions(v), dtoReadError(e)
}
func (r *opsReader) StartLaunch(in HQLaunchIn) (HQLaunch, error) {
	v, e := r.read.StartLaunch(display.HQLaunchIn{Project: in.Project, Definition: in.Definition, Place: in.Place, Name: in.Name, Workspace: display.HQWorkspaceIn{ID: in.Workspace.ID, New: in.Workspace.New}})
	return dtoHQLaunch(v), dtoReadError(e)
}
func (r *opsReader) LaunchState(id string) (HQLaunch, bool) {
	v, ok := r.read.LaunchState(id)
	return dtoHQLaunch(v), ok
}
func (r *opsReader) CancelLaunch(id string) (HQLaunch, bool) {
	v, ok := r.read.CancelLaunch(id)
	return dtoHQLaunch(v), ok
}
func (r *opsReader) Stop(name string) (HQStopped, error) {
	v, e := r.read.Down(name)
	return dtoHQStopped(v), dtoReadError(e)
}
func (r *opsReader) ProjectCatalog(path domainplace.Project) (*catalog.Catalog, error) {
	v, e := r.read.ProjectCatalog(path)
	return v, dtoReadError(e)
}
func (r *opsReader) GlobalCatalog() *catalog.Catalog { return r.read.GlobalCatalog() }
func (r *opsReader) CheckDefinitionRename(path domainplace.Project) error {
	return dtoReadError(r.read.CheckDefinitionRename(path))
}
func (r *opsReader) PromptRuns(project domainplace.Project, definition, place string) ([]PromptRun, error) {
	v, e := r.read.PromptRuns(project, definition, place)
	var out []PromptRun
	if v != nil {
		out = make([]PromptRun, len(v))
		for i, x := range v {
			out[i] = dtoPromptRun(x)
		}
	}
	return out, dtoReadError(e)
}
func (r *opsReader) PromptHistory(project domainplace.Project, definition, place, member, running string) (PromptHistory, error) {
	v, e := r.read.PromptHistory(project, definition, place, member, running)
	return dtoPromptHistory(v), dtoReadError(e)
}
func dtoReadError(err error) error {
	if err == nil {
		return nil
	}
	if e, ok := errors.AsType[*display.HQError](err); ok {
		return &HQError{Status: e.Status, At: e.At, Text: e.Text, SuggestedName: e.SuggestedName}
	}
	return &HQError{Status: http.StatusInternalServerError, Text: err.Error()}
}

// ReadAdapter is the HTTP-facing interface implemented by the ops conversion boundary.
type ReadAdapter interface {
	Activity
	HQ
	Applier
	PromptReader
	CatalogProvider
	FocusMember(team, member string) error
	CheckDefinitionRename(domainplace.Project) error
}
