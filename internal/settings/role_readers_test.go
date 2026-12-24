package settings

import (
	"slices"
	"testing"
)

func TestRoleReadershipScopesProjectRowsAndKeepsGlobalOrder(t *testing.T) {
	one := RoleReader{Team: "first", Group: "one", Member: "lead"}
	two := RoleReader{Team: "second", Group: "two", Member: "builder", Index: 1}
	shared := RoleReader{Team: "shared", Group: "global", Member: "editor"}
	uses := []RoleUse{{"writer", one}, {"writer", two}, {"writer", shared}, {"reader", two}}
	grouped := RoleReadership(uses, true)
	if !slices.Equal(grouped["one"]["writer"], []RoleReader{one}) ||
		!slices.Equal(grouped["two"]["writer"], []RoleReader{two}) ||
		!slices.Equal(grouped["global"]["writer"], []RoleReader{one, two, shared}) ||
		!slices.Equal(grouped["global"]["reader"], []RoleReader{two}) {
		t.Fatalf("grouped readers = %+v", grouped)
	}
	single := RoleReadership(uses, false)
	if len(single) != 1 || !slices.Equal(single[""]["writer"], []RoleReader{one, two, shared}) {
		t.Fatalf("single project readers = %+v", single)
	}
}
