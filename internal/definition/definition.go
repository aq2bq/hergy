// Package definition is a team's type: what a team booted from it is made of,
// and who hands the turn to whom (I1, I2). A Definition is a set of files; a
// team is a run of one definition (internal/ops/internal/team).
//
// The nodes and the edges are the one graph the whole of hergy projects from
// (d-11f8, refactor-design.md の 1a 節): the figure, the activity, the two
// lists, a member's prompt and validate all read this graph and add nothing to
// it. The kinds of node are not a closed enumeration — another kind may be added
// — so everything here looks at Node and Edge and never at a kind's own fields
// (I12e).
package definition

import (
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/source"
)

// Definition is one team definition, read: the directory teams/<name>/ and the
// files in it.
type Definition struct {
	// Name is the directory name under teams/.
	Name domainname.DefinitionName
	// Description is one line: which case the team is meant for (d-5f55). It is
	// required, and the team's behaviour does not read it.
	Description string
	// Graph is the nodes and the edges.
	Graph *Graph
	// Version is the format version team.yaml wrote.
	Version int
	// Dir is the definition's own directory, and TeamYAML the file it was read
	// from.
	Dir      string
	TeamYAML domainplace.Seen
	// Layer is where it was found (local or global). The layer stays inside
	// hergy: it is not a word a person reads (I11).
	Layer string

	// Agreement is the team's own agreement: agreement.md in the definition's
	// own directory, with HasAgreement saying whether the team wrote one. It is
	// optional. A member's role document is not the definition's to carry: the
	// catalog looks it up (catalog.Role), because a name is looked up in one
	// place (K1).
	Agreement    source.Doc
	HasAgreement bool
	// Prompt is the definition's own prompt template, empty when it writes none
	// (the member prompt in the locales is used).
	Prompt string
	// Ledger is the ledger: rules: what each write a member of this team makes
	// must be, and which member may make it (spec-ledger). Empty when the
	// definition writes none.
	Ledger []Ledger
}

type (
	// Graph is the Settings topology read from YAML.
	Graph = settings.Graph
	// MemberNode is the configured frame of one member.
	MemberNode = settings.MemberNode
	// WorkerNode is the worker slot described by a workers: entry.
	WorkerNode = settings.WorkerSlot
	// Human is the human endpoint of the graph.
	Human = settings.Human
	// NodeKind identifies the kind of an endpoint.
	NodeKind = settings.NodeKind
	// NodeID identifies a named endpoint.
	NodeID = settings.NodeID
	// Node is an endpoint with an identity.
	Node = settings.Node
	// Edge connects two endpoints.
	Edge = settings.Edge
	// Problem identifies a Settings diagnostic.
	Problem = settings.Problem
)

// The node kinds used in a team definition.
const (
	KindHuman  = settings.KindHuman
	KindMember = settings.KindMember
	KindWorker = settings.KindWorker
)

// NewGraph builds the topology of a team definition.
func NewGraph(members []MemberNode, workers []WorkerNode, turns []Edge) *Graph {
	return settings.NewGraph(members, workers, turns)
}
