package web

import (
	"github.com/aq2bq/hergy/internal/app"
	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
)

func (k apiTeam) topology(name, at, run string) (app.RunTopology, *apiErr) {
	var empty app.RunTopology
	if at != "project" && at != "global" {
		return empty, refuse(422, i18n.T("web.prompt.choose_place"))
	}
	ref, bad := k.s.resourceRef(place.Definition, at, name)
	if bad != nil {
		return empty, bad
	}
	runs, err := k.s.promptRuns(k.s.cat.Base(), name, at)
	if err != nil {
		return empty, refuse(503, err.Error())
	}
	topology, failure := app.OpenTopology(k.s.resources(), ref, run, modelRuns(runs))
	return topology, k.s.resourceFailure(failure, nil, false)
}

func modelRuns(runs []PromptRun) []display.PromptRun {
	out := make([]display.PromptRun, 0, len(runs))
	for _, run := range runs {
		out = append(out, display.PromptRun{Team: run.Team, Project: run.Project})
	}
	return out
}

func (k apiTeam) getTopology(name, at, run string) (any, *apiErr) {
	t, bad := k.topology(name, at, run)
	if bad != nil {
		return nil, bad
	}
	return apiTeamGet{Doc: k.s.t2DocWithAgree(t.Definition, nil), Text: t.Text, Hash: t.Hash,
		Path: run, Effective: at, Modified: t.Modified, Problem: t.Problem}, nil
}

func (k apiTeam) saveTopology(name string, in apiIn) (any, *apiErr) {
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
	return apiSaved{Doc: k.s.t2DocWithAgree(saved.Definition, nil), Text: saved.Text, Hash: saved.Hash,
		Path: in.Run, Modified: saved.Modified}, nil
}
