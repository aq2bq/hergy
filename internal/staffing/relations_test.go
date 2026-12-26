package staffing

import (
	"errors"
	"reflect"
	"testing"
)

func TestRelationRules(t *testing.T) {
	studio := Run{"studio", "studio-1"}
	audit := Run{"audit", "audit-1"}
	design := Run{"design", "design-1"}
	review := Run{"review", "review-1"}
	tree := Relation{ParentChild, studio, audit}
	peer := Relation{Pair, studio, audit}
	cases := []struct {
		name     string
		existing []Relation
		link     Relation
		reason   LinkReason
		end      Run
		role     string
	}{
		{name: "first child", link: tree},
		{name: "first pair", link: peer},
		{name: "same parent", existing: []Relation{tree}, link: tree},
		{name: "same pair reversed", existing: []Relation{peer}, link: Relation{Pair, audit, studio}},
		{name: "parent reversed", existing: []Relation{tree}, link: Relation{ParentChild, audit, studio}, reason: RelationExists},
		{name: "pair over parent", existing: []Relation{tree}, link: peer, reason: RelationExists},
		{name: "parent over pair", existing: []Relation{peer}, link: tree, reason: RelationExists},
		{name: "second child", existing: []Relation{tree}, link: Relation{ParentChild, studio, design}},
		{name: "second parent", existing: []Relation{tree}, link: Relation{ParentChild, design, audit}, reason: RelationLimit, end: audit, role: "child"},
		{name: "child can parent", existing: []Relation{tree}, link: Relation{ParentChild, audit, design}},
		{name: "pair can parent", existing: []Relation{peer}, link: Relation{ParentChild, studio, design}},
		{name: "pair can have parent", existing: []Relation{peer}, link: Relation{ParentChild, design, audit}},
		{name: "parent can pair", existing: []Relation{tree}, link: Relation{Pair, studio, design}},
		{name: "child can pair", existing: []Relation{tree}, link: Relation{Pair, design, audit}},
		{name: "second pair at A", existing: []Relation{peer}, link: Relation{Pair, audit, design}, reason: RelationLimit, end: audit, role: "pair"},
		{name: "second pair at B", existing: []Relation{peer}, link: Relation{Pair, design, studio}, reason: RelationLimit, end: studio, role: "pair"},
		{name: "other pair", existing: []Relation{peer}, link: Relation{Pair, design, review}},
		{name: "cycle", existing: []Relation{tree, {ParentChild, audit, design}}, link: Relation{ParentChild, design, studio}, reason: RelationCycle},
		{name: "self parent", link: Relation{ParentChild, studio, studio}, reason: SelfRelation},
		{name: "self pair", link: Relation{Pair, studio, studio}, reason: SelfRelation},
		{name: "unknown kind", link: Relation{0, studio, audit}, reason: UnknownRelation},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var r Relations
			for _, existing := range tc.existing {
				if err := r.Link(existing); err != nil {
					t.Fatal(err)
				}
			}
			err := r.Link(tc.link)
			if tc.reason == "" {
				if err != nil {
					t.Fatal(err)
				}
				n := len(tc.existing) + 1
				if tc.name == "same parent" || tc.name == "same pair reversed" {
					n--
				}
				if len(r.All()) != n {
					t.Fatalf("relations = %v, want %d", r.All(), n)
				}
				return
			}
			var refusal LinkRefusal
			if !errors.As(err, &refusal) || refusal != (LinkRefusal{tc.reason, tc.end, tc.role}) {
				t.Fatalf("refusal = %#v, want %q for %v as %q", err, tc.reason, tc.end, tc.role)
			}
			if !reflect.DeepEqual(r.All(), tc.existing) {
				t.Fatalf("rejected link changed relations: %v", r.All())
			}
		})
	}
}

func TestRelationCounterpartsAndRemoval(t *testing.T) {
	studio := Run{"studio", "studio-1"}
	audit := Run{"audit", "audit-1"}
	design := Run{"design", "design-1"}
	var r Relations
	for _, link := range []Relation{{ParentChild, studio, audit}, {Pair, studio, design}} {
		if err := r.Link(link); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.Of(studio); !reflect.DeepEqual(got, []Counterpart{{"child", audit}, {"pair", design}}) {
		t.Fatalf("studio counterparts = %v", got)
	}
	if got := r.Of(audit); !reflect.DeepEqual(got, []Counterpart{{"parent", studio}}) {
		t.Fatalf("audit counterparts = %v", got)
	}
	if err := r.Unlink(audit, studio); err != nil {
		t.Fatal(err)
	}
	var refusal LinkRefusal
	if err := r.Unlink(studio, audit); !errors.As(err, &refusal) || refusal != (LinkRefusal{Reason: NoRelation}) {
		t.Fatalf("second unlink = %v, relations %v", err, r.All())
	}
	r.Retire(studio)
	if len(r.All()) != 0 {
		t.Fatalf("retire left %v", r.All())
	}
}
