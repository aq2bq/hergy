package check

import (
	"github.com/aq2bq/hergy/internal/domain/document"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/settings/templatefile"
	"github.com/aq2bq/hergy/internal/settings/templateyaml"
)

// TemplateInput is what one team template's check needs.
type TemplateInput struct {
	Catalog *catalog.Catalog        // reads the two layers
	Name    string                  // the template name (the teams/<name>/ directory)
	Layer   string                  // source.LayerLocal or source.LayerGlobal
	Ops     []settings.TemplateEdit // applied to the saved team.yaml, in order, before checking
}

// TemplateNode is one node of the figure: the human or a member.
type TemplateNode struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`           // "human" or "member"
	Role string `json:"role,omitempty"` // the member's role; "" for the human
}

// TemplateWorker is one worker of the figure.
type TemplateWorker struct {
	From    string `json:"from"`
	Purpose string `json:"purpose"`
	Profile string `json:"profile"`
}

// TemplateGraph is the figure's data (spec 1.4): the human and the members as nodes,
// the workers, the turns of the draft, and the turns of the saved file.
type TemplateGraph struct {
	Nodes      []TemplateNode   `json:"nodes"`
	Workers    []TemplateWorker `json:"workers"`
	Turns      [][2]string      `json:"turns"`
	SavedTurns [][2]string      `json:"savedTurns"`
}

// TemplateCounts are the numbers a list row shows.
type TemplateCounts struct {
	Members int `json:"members"`
	Workers int `json:"workers"`
	Turns   int `json:"turns"`
}

// TemplateReport is what one team template's check found (C2).
type TemplateReport struct {
	Problems []Finding      `json:"problems"`
	Graph    TemplateGraph  `json:"graph"`
	Counts   TemplateCounts `json:"counts"`
}

// InspectTemplate checks one team template's team.yaml (C2): it applies Ops to the saved
// text, lays it over the catalog with catalog.With, and calls check.Template.
//
// The findings are the ones hergy validate prints, so a screen shows no sentence
// of its own (X1, V2). The figure's data comes from the template read through
// the overlaid text; the saved turns come from the file on disk, before the ops,
// so a screen can draw what the draft took away. An op that names something the
// file does not hold is a finding that stops, and the figure is built from as
// far as the ops got; a template that does not read still answers with the
// findings and the figure as far as it read.
func InspectTemplate(in TemplateInput) TemplateReport {
	cat := in.Catalog
	if cat == nil {
		return TemplateReport{}
	}
	path := cat.TeamYAML(in.Name, in.Layer)

	overlay := cat
	var opErr error
	if saved, err := cat.Reader().Read(document.Doc{Path: path}); err == nil {
		var applied string
		applied, opErr = templateyaml.ApplyEdits(saved, cat.Display(path), in.Ops)
		overlay = cat.With(path, applied)
	}

	draft, _ := overlay.Template(in.Name, in.Layer)
	saved, _ := cat.Template(in.Name, in.Layer)

	report := TemplateReport{
		Problems: Template(Input{Catalog: overlay, Name: in.Name, Layer: in.Layer}),
		Graph:    templateGraph(draft, saved),
		Counts:   templateCounts(draft),
	}
	if opErr != nil {
		report.Problems = []Finding{{Stops: true, Text: opErr.Error()}}
	}
	// A leftover agreement every team template used to share is one break on every
	// template, whatever its own file says (d-31ad, T13 R1).
	report.Problems = append(sharedAgreementFindings(cat), report.Problems...)
	return report
}

// templateGraph is the figure's data: the draft (the ops applied), and the turns of
// the saved file (the ops not applied), so a screen tells a turn the draft added
// from one it took away.
func templateGraph(draft, saved *templatefile.File) TemplateGraph {
	var g TemplateGraph
	if draft != nil {
		g.Nodes = append(g.Nodes, TemplateNode{ID: "human", Kind: "human"})
		for _, member := range draft.Graph.Members {
			g.Nodes = append(g.Nodes, TemplateNode{ID: member.Name.String(), Kind: "member", Role: member.Role})
		}
		for _, worker := range draft.Graph.Workers {
			g.Workers = append(g.Workers, TemplateWorker{From: worker.From, Purpose: worker.Purpose.String(), Profile: worker.Profile})
		}
		g.Turns = templateTurnPairs(draft)
	}
	if saved != nil {
		g.SavedTurns = templateTurnPairs(saved)
	}
	return g
}

// templateTurnPairs is one template's turns: the ends as the short names a settings
// file writes ("human" for the human), which is what a screen draws them by.
func templateTurnPairs(def *templatefile.File) [][2]string {
	out := make([][2]string, 0, len(def.Graph.DefinedEdges))
	for _, edge := range def.Graph.DefinedEdges {
		out = append(out, [2]string{edge.From.String(), edge.To.String()})
	}
	return out
}

// templateCounts is the numbers a list row shows, from the template's figure.
func templateCounts(def *templatefile.File) TemplateCounts {
	if def == nil {
		return TemplateCounts{}
	}
	return TemplateCounts{
		Members: len(def.Graph.Members),
		Workers: len(def.Graph.Workers),
		Turns:   len(def.Graph.DefinedEdges),
	}
}
