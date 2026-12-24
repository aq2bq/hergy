package ops

import (
	"slices"
	"testing"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
)

func TestRexWatcherRuleMatchesTheStartCommand(t *testing.T) {
	project, err := domainplace.NewProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rule := watcherRule(executable())
	start := watcherCommand("sample", project)
	for _, argv := range [][]string{start, start[:len(start)-2], slices.Concat(start[:len(start)-1], []string{"ja"})} {
		if got := rule.Check(argv, project.String()); got.Reason != "" {
			t.Fatalf("watcher plan does not match its rule: %+v", got)
		}
	}
}
