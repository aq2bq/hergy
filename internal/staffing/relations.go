package staffing

import "slices"

// Run identifies one launch of a named team instance.
type Run struct {
	Instance string
	Launch   LaunchRef
}

// RelationKind specifies the rules and roles of a relation.
type RelationKind uint8

// ParentChild is directional and Pair is symmetric.
const (
	ParentChild RelationKind = iota + 1
	Pair
)

type relationEnd struct {
	role  string
	limit int
}

type relationRule struct {
	directed bool
	ends     [2]relationEnd
}

var relationRules = map[RelationKind]relationRule{
	ParentChild: {directed: true, ends: [2]relationEnd{{role: "parent"}, {role: "child", limit: 1}}},
	Pair:        {ends: [2]relationEnd{{role: "pair", limit: 1}, {role: "pair", limit: 1}}},
}

// Relation connects two live launches. In a ParentChild relation, A is the parent.
type Relation struct {
	Kind RelationKind
	A, B Run
}

func (r Relation) ends() [2]Run          { return [2]Run{r.A, r.B} }
func (r Relation) involves(run Run) bool { return r.A == run || r.B == run }
func (r Relation) between(a, b Run) bool {
	return r.A == a && r.B == b || r.A == b && r.B == a
}

// Counterpart describes the other launch's role from one end of a relation.
type Counterpart struct {
	Kind string
	Run  Run
}

// LinkReason identifies the rule that refused a link.
type LinkReason string

// Reasons returned by Relations and the registration checks of its store.
const (
	UnknownRelation LinkReason = "unknown relation kind"
	SelfRelation    LinkReason = "cannot link a team instance to itself"
	RunNotLive      LinkReason = "team instance is not running"
	RelationExists  LinkReason = "team instances already have a relation"
	RelationLimit   LinkReason = "team instance already has a relation in this role"
	RelationCycle   LinkReason = "relation would create a cycle"
	NoRelation      LinkReason = "team instances have no relation"
)

// LinkRefusal keeps the reason and the endpoint whose role is unavailable.
type LinkRefusal struct {
	Reason LinkReason
	Run    Run
	Role   string
}

func (e LinkRefusal) Error() string { return string(e.Reason) }

// Relations is a set of launch-scoped relations. Its zero value is empty.
type Relations struct {
	rows []Relation
}

// Link adds the relation once after checking the roles of both launches.
func (r *Relations) Link(link Relation) error {
	rule, ok := relationRules[link.Kind]
	if !ok {
		return LinkRefusal{Reason: UnknownRelation}
	}
	if link.A.Instance == link.B.Instance {
		return LinkRefusal{Reason: SelfRelation}
	}
	if existing, ok := r.Between(link.A, link.B); ok {
		if existing.Kind == link.Kind && (!rule.directed || existing.A == link.A) {
			return nil
		}
		return LinkRefusal{Reason: RelationExists}
	}
	for i, end := range link.ends() {
		role := rule.ends[i]
		if role.limit > 0 && r.count(end, link.Kind, role.role) >= role.limit {
			return LinkRefusal{Reason: RelationLimit, Run: end, Role: role.role}
		}
	}
	if rule.directed && r.reaches(link.Kind, link.B, link.A) {
		return LinkRefusal{Reason: RelationCycle}
	}
	r.rows = append(r.rows, link)
	return nil
}

func (r Relations) count(run Run, kind RelationKind, role string) int {
	n := 0
	for _, row := range r.rows {
		if row.Kind == kind {
			for i, end := range row.ends() {
				if end == run && relationRules[kind].ends[i].role == role {
					n++
				}
			}
		}
	}
	return n
}

func (r Relations) reaches(kind RelationKind, from, target Run) bool {
	pending := []Run{from}
	for len(pending) > 0 {
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if current == target {
			return true
		}
		for _, row := range r.rows {
			if row.Kind == kind && row.A == current {
				pending = append(pending, row.B)
			}
		}
	}
	return false
}

// Unlink removes the relation between the two launches in either order.
func (r *Relations) Unlink(a, b Run) error {
	at := slices.IndexFunc(r.rows, func(row Relation) bool { return row.between(a, b) })
	if at < 0 {
		return LinkRefusal{Reason: NoRelation}
	}
	r.rows = slices.Delete(r.rows, at, at+1)
	return nil
}

// Retire removes every relation of this launch.
func (r *Relations) Retire(run Run) {
	r.rows = slices.DeleteFunc(r.rows, func(row Relation) bool { return row.involves(run) })
}

// Of returns the counterparts of this launch in insertion order.
func (r Relations) Of(run Run) []Counterpart {
	var out []Counterpart
	for _, row := range r.rows {
		for i, end := range row.ends() {
			if end == run {
				other := 1 - i
				out = append(out, Counterpart{Kind: relationRules[row.Kind].ends[other].role, Run: row.ends()[other]})
			}
		}
	}
	return out
}

// ParentOf finds the parent of this launch.
func (r Relations) ParentOf(run Run) (Run, bool) {
	for _, row := range r.rows {
		if row.Kind == ParentChild && row.B == run {
			return row.A, true
		}
	}
	return Run{}, false
}

// Between finds a relation between the two launches in either order.
func (r Relations) Between(a, b Run) (Relation, bool) {
	for _, row := range r.rows {
		if row.between(a, b) {
			return row, true
		}
	}
	return Relation{}, false
}

// All returns a detached copy in insertion order.
func (r Relations) All() []Relation { return slices.Clone(r.rows) }
