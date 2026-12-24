package main

import (
	"strings"
	"testing"
)

func TestDomainCoverageMergesBlocksAndKeepsPackagesSeparate(t *testing.T) {
	profile := `mode: set
github.com/aq2bq/hergy/internal/settings/graph.go:1.1,1.2 3 0
github.com/aq2bq/hergy/internal/settings/graph.go:1.1,1.2 3 1
github.com/aq2bq/hergy/internal/settings/graph.go:1.1,1.2 3 0
github.com/aq2bq/hergy/internal/settings/graph.go:2.1,2.2 1 0
github.com/aq2bq/hergy/internal/staffing/plan.go:1.1,1.2 7 1
`
	got, err := readDomainCoverage(strings.NewReader(profile))
	if err != nil {
		t.Fatal(err)
	}
	for pkg, want := range map[string]coverageCount{
		"internal/settings": {total: 4, covered: 3},
		"internal/staffing": {total: 7, covered: 7},
	} {
		if got[pkg] != want {
			t.Errorf("%s coverage = %+v, want %+v", pkg, got[pkg], want)
		}
	}
}
