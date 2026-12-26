package web

import (
	"github.com/aq2bq/hergy/internal/app"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
)

func (k apiTemplate) topology(name, at, run string) (app.RunTopology, *apiErr) {
	var empty app.RunTopology
	if at != "project" && at != "global" {
		return empty, refuse(422, i18n.T("web.prompt.choose_place"))
	}
	ref, bad := k.s.resourceRef(place.Template, at, name)
	if bad != nil {
		return empty, bad
	}
	runs, err := k.s.promptRuns(k.s.cat.Base(), name, at)
	if err != nil {
		return empty, refuse(503, err.Error())
	}
	topology, failure := app.OpenTopology(k.s.resources(), ref, run, runs)
	return topology, k.s.resourceFailure(failure, nil, false)
}

func (k apiTemplate) getTopology(name, at, run string) (any, *apiErr) {
	t, bad := k.topology(name, at, run)
	if bad != nil {
		return nil, bad
	}
	return apiTemplateGet{Doc: k.s.t2DocWithAgree(t.Template, nil), Text: t.Text, Hash: t.Hash,
		Path: run, Effective: at, Modified: t.Modified, Problem: t.Problem}, nil
}

func (k apiTemplate) saveTopology(name string, in apiIn) (any, *apiErr) {
	t, bad := k.topology(name, in.Place.String(), in.Run)
	if bad != nil {
		return nil, bad
	}
	body, bad := t2DecodeOps(in)
	if bad != nil {
		return nil, bad
	}
	saved, failure := t.Save(in.Hash, body.ops, in.Reset)
	if failure != nil {
		return nil, k.s.resourceFailure(failure, nil, false)
	}
	return apiSaved{Doc: k.s.t2DocWithAgree(saved.Template, nil), Text: saved.Text, Hash: saved.Hash,
		Path: in.Run, Modified: saved.Modified}, nil
}
