package rexclient

import "testing"

func TestLayoutSelectsTheFirstBlockAndInnermostDownBorder(t *testing.T) {
	lead, review, build := &LayoutNode{Block: "lead"}, &LayoutNode{Block: "review"}, &LayoutNode{Block: "build"}
	inner := &Split{Direction: "vertical", Before: lead, After: review}
	outer := &Split{Direction: "vertical", Before: &LayoutNode{Split: inner}, After: build}
	layout := &LayoutNode{Split: outer}
	if got := layout.First(); got != lead.Block {
		t.Fatalf("first block = %q, want %q", got, lead.Block)
	}
	var absent *LayoutNode
	if absent.First() != "" {
		t.Fatal("missing layout has a first block")
	}
	for _, tc := range []struct {
		block, direction string
		want             *Split
	}{
		{"lead", "down", inner},
		{"review", "down", outer},
		{"build", "down", nil},
		{"missing", "down", nil},
		{"lead", "right", nil},
	} {
		if got := layout.Border(tc.block, tc.direction); got != tc.want {
			t.Errorf("border %s/%s = %+v, want %+v", tc.block, tc.direction, got, tc.want)
		}
	}
}
