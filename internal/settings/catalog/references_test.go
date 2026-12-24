package catalog

import (
	"path/filepath"
	"testing"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/source"
)

func TestGlobalProfileRenameSkipsProjectOverride(t *testing.T) {
	l := newLayers(t)
	l.writeFullTeam(t, source.LayerLocal, "demo", "project definition")
	l.writeFullTeam(t, source.LayerGlobal, "demo", "global definition")
	cat := l.catalog()
	local := filepath.Join(l.local, "teams", "demo", "team.yaml")
	global := filepath.Join(l.global, "teams", "demo", "team.yaml")

	refs, failures := cat.ResourceReferences([]*Catalog{cat}, source.LayerGlobal, domainplace.Profile, "researcher")
	if len(failures) != 0 || len(refs) != 1 || refs[0].Path != global || len(refs[0].Ops) != 1 {
		t.Fatalf("refs = %+v, failures = %v, want only the global worker reference", refs, failures)
	}

	fallback := cat.With(cat.ProjectProfileFile(), "version: 1\nprofiles: {}\n")
	refs, failures = fallback.ResourceReferences([]*Catalog{fallback, fallback}, source.LayerGlobal, domainplace.Profile, "researcher")
	if len(failures) != 0 || len(refs) != 2 || refs[0].Path != local || refs[1].Path != global {
		t.Fatalf("refs = %+v, failures = %v, want each physical definition once", refs, failures)
	}
}
