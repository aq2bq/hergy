// Package settings owns the templates and rules that configure a team template.
package settings

import domainname "github.com/aq2bq/hergy/internal/domain/name"

// MemberNode is one member of a template: the frame team.yaml writes. The
// engine it runs (its profile) and the prompt it is handed are projections of
// the template and the catalog, not fields of the frame.
type MemberNode struct {
	Name    domainname.MemberName // the short name team.yaml writes
	Role    string
	Profile string
	Cwd     string
	// Prompt is the member's own prompt, with HasPrompt saying whether it wrote
	// one. 段 5 keeps this; the default comes from the locales.
	Prompt    string
	HasPrompt bool
}

// ID is the node's identity in the graph: a member is its name.
func (m MemberNode) ID() NodeID { return NodeID{Kind: KindMember, Name: m.Name.String()} }

// WorkerSlot is the purpose and profile a template offers a member for a hire.
// The hiring member and purpose identify the slot (I12c).
type WorkerSlot struct {
	From    string // the member that hires it
	Purpose domainname.Purpose
	Profile string
}

// ID is the node's identity: the hiring member and the purpose.
func (w WorkerSlot) ID() NodeID {
	return NodeID{Kind: KindWorker, Name: w.From + "/" + w.Purpose.String()}
}

// Human is the human: one person, outside every team template, who decides. In the graph
// it is the team template's boundary (I12b, d-11f8). Its name in a settings file is
// fixed.
type Human struct{}

// ID is the human's identity, the one node whose name is fixed.
func (Human) ID() NodeID { return NodeID{Kind: KindHuman, Name: humanName} }

// NodeKind is the kind of a node. It is not a closed enumeration: the kinds
// bit is what a name is read by and what the edges of that kind mean, and
// another kind can be added without changing the edges or the invariants
// (I12e).
type NodeKind string

// The kinds of node hergy has now.
const (
	KindHuman  NodeKind = "human"
	KindMember NodeKind = "member"
	KindWorker NodeKind = "worker"
)

const humanName = "human"

// nodeKind is one kind of node: how a name of that kind is read from a settings
// file, and what the turn invariants say about a node of it. Adding a kind is
// adding one entry here; nothing that reads Node and Edge changes (I12e, 1 節).
type nodeKind struct {
	// byName says a settings file writes a node of this kind by its name alone:
	// the human and a member. Another kind is written "<kind>:<name>".
	byName bool
	// noTurnKey is the locale key of the message a node of this kind with no
	// outgoing turn gets (I12a), or "" when a node of this kind cannot be
	// without one: a worker's edge back to the member that hired it is made by
	// workers:, not written.
	noTurnKey string
}

// nodeKinds is every kind hergy has now. A settings file writes the human as
// "human" and a member by its name; a name written as "<kind>:<name>" is read
// and stopped (d-11f8 keeps the shape open for the kinds to come).
var nodeKinds = map[NodeKind]nodeKind{
	KindHuman:  {byName: true, noTurnKey: "error.graph_human_no_turn"},
	KindMember: {byName: true, noTurnKey: "error.graph_member_no_turn"},
	KindWorker: {},
}

// NodeID is a node's kind and its name. A settings file writes a member by its
// name, the human as "human", and another kind as "<kind>:<name>"
// (d-11f8).
type NodeID struct {
	Kind NodeKind
	Name string
}

// Node is one node of the graph: something that can receive the turn and hand it
// on. Everything that reads the graph reads Node and Edge only, so a kind added
// later needs no change there.
type Node interface {
	ID() NodeID
}

// Edge is one turn: one node hands the turn to another.
type Edge struct {
	From NodeID
	To   NodeID
}

// EndpointProblems reports missing ends in source-to-destination order.
func (e Edge) EndpointProblems(known func(NodeID) bool) []Problem {
	var problems []Problem
	if !known(e.From) {
		problems = append(problems, Problem{
			Sev: Error, Field: "turns", Key: "error.graph_edge_from",
			Args: []any{e.String(), e.From.String()},
		})
	}
	if !known(e.To) {
		problems = append(problems, Problem{
			Sev: Error, Field: "turns", Key: "error.graph_edge_to",
			Args: []any{e.String(), e.To.String()},
		})
	}
	return problems
}

// RenameMember returns the edge with any references to that member renamed.
func (e Edge) RenameMember(old, next string) Edge {
	if e.From == memberID(old) {
		e.From = memberID(next)
	}
	if e.To == memberID(old) {
		e.To = memberID(next)
	}
	return e
}
