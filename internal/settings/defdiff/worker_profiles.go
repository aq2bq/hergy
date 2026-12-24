package defdiff

import (
	"maps"
	"slices"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/settings"
)

// WorkerProfileChanges lists worker purposes whose next hire uses a changed
// profile. Profiles used by members are covered by the member changes.
func WorkerProfileChanges(before, after View) []domainname.Purpose {
	if before.Def == nil || after.Def == nil {
		return nil
	}
	named := make(map[string]bool, len(after.Def.Graph.Members))
	for _, member := range after.Def.Graph.Members {
		named[member.Profile] = true
	}
	var out []domainname.Purpose
	said := map[domainname.Purpose]bool{}
	for _, worker := range after.Def.Graph.Workers {
		if named[worker.Profile] || said[worker.Purpose] {
			continue
		}
		old, had := before.Profiles[worker.Profile]
		next, ok := after.Profiles[worker.Profile]
		if !had || !ok || sameProfile(old, next) {
			continue
		}
		said[worker.Purpose] = true
		out = append(out, worker.Purpose)
	}
	return out
}

// sameProfile reports whether two readings of one profile start a pane the same
// way: the kind, the args and the env are what a launch reads.
func sameProfile(a, b settings.Profile) bool {
	return a.Kind == b.Kind && slices.Equal(a.Args, b.Args) && maps.Equal(a.Env, b.Env)
}
