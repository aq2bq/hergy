package settings

import (
	"slices"
	"testing"
)

func TestLayerPresenceResolvesEffectiveAndHiddenPlaces(t *testing.T) {
	for _, tc := range []struct {
		p    LayerPresence
		want LayerResolution
	}{
		{LayerPresence{}, LayerResolution{Effective: "missing"}},
		{LayerPresence{Project: true}, LayerResolution{Effective: "project"}},
		{LayerPresence{Global: true}, LayerResolution{Effective: "global"}},
		{LayerPresence{Project: true, Global: true}, LayerResolution{Effective: "project", Hidden: "global"}},
	} {
		if got := tc.p.Resolve("missing"); got != tc.want {
			t.Errorf("%+v resolves to %+v, want %+v", tc.p, got, tc.want)
		}
	}
}

func TestResolveNamesPreservesTheFirstLayerAndOrder(t *testing.T) {
	got := ResolveNames([]string{"second", "first", "first"}, []string{"first", "third"}, []string{"third", "fourth"})
	want := []NameChoice{{"second", 0}, {"first", 0}, {"third", 1}, {"fourth", 2}}
	if !slices.Equal(got, want) {
		t.Fatalf("ResolveNames = %v, want %v", got, want)
	}
}
