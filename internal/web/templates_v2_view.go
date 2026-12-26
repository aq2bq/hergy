package web

import (
	"fmt"

	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/templatefile"
)

// This file holds the team template screen's own words (r-0f8c): one edit as a panel
// sends it. The screen draws these; it builds no sentence that a check would say
// (spec-team templates X1).

// t2Op is one edit a panel sends. It is the JSON shape of a template.Op.
type t2Op struct {
	Kind    string `json:"kind"`
	Text    string `json:"text"`
	Member  string `json:"member"`
	Role    string `json:"role"`
	Profile string `json:"profile"`
	From    string `json:"from"`
	To      string `json:"to"`
	Purpose string `json:"purpose"`
	Old     string `json:"old"`
	New     string `json:"new"`
}

// op is the op in the model's words.
func (o t2Op) op() (settings.TemplateEdit, error) {
	switch o.Kind {
	case "description":
		return settings.DescriptionEdit{Text: o.Text}, nil
	case "addTurn":
		return settings.AddEdgeEdit{From: t2Node(o.From), To: t2Node(o.To)}, nil
	case "removeTurn":
		return settings.RemoveEdgeEdit{From: t2Node(o.From), To: t2Node(o.To)}, nil
	case "addWorker":
		return settings.AddWorkerEdit{From: o.From, Purpose: o.Purpose, Profile: o.Profile}, nil
	case "removeWorker":
		return settings.RemoveWorkerEdit{From: o.From, Purpose: o.Purpose}, nil
	case "workerProfile":
		return settings.WorkerProfileEdit{From: o.From, Purpose: o.Purpose, Profile: o.Profile}, nil
	case "workerPurpose":
		return settings.WorkerPurposeEdit{From: o.From, Purpose: o.Old, NewPurpose: o.New}, nil
	case "memberRole":
		return settings.MemberRoleEdit{Member: o.Member, Role: o.Role}, nil
	case "memberProfile":
		return settings.MemberProfileEdit{Member: o.Member, Profile: o.Profile}, nil
	case "addMember":
		return settings.AddMember(o.Member, o.Role, o.Profile), nil
	case "removeMember":
		return settings.RemoveMember(o.Member), nil
	case "renameMember":
		return settings.RenameMember(o.Member, o.New), nil
	case "moveWorker":
		return settings.MoveWorker(o.From, o.Purpose, o.To), nil
	}
	return nil, fmt.Errorf("unknown op %q", o.Kind)
}

// t2Ops is a panel's ops in the model's words.
func t2Ops(in []t2Op) ([]settings.TemplateEdit, error) {
	out := make([]settings.TemplateEdit, 0, len(in))
	for _, o := range in {
		op, err := o.op()
		if err != nil {
			return nil, err
		}
		out = append(out, op)
	}
	return out, nil
}

// t2Node is a name as a node identity: "human" is the human, anything else a
// member (spec-team templates 1.4.1).
func t2Node(name string) settings.NodeID {
	if name == "human" {
		return (settings.Human{}).ID()
	}
	return settings.NodeID{Kind: settings.KindMember, Name: name}
}

// t2Turn is one turn of the figure: who hands the turn to whom.
type t2Turn struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// t2TurnsOf is the template's turns: as written, short names.
func t2TurnsOf(def *templatefile.File) []t2Turn {
	if def == nil || def.Graph == nil {
		return nil
	}
	out := make([]t2Turn, 0, len(def.Graph.DefinedEdges))
	for _, edge := range def.Graph.DefinedEdges {
		out = append(out, t2Turn{From: edge.From.String(), To: edge.To.String()})
	}
	return out
}
