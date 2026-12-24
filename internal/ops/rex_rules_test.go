package ops

import (
	"slices"
	"testing"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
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

func TestWatcherCommandKeepsTheReleaseArgvOrder(t *testing.T) {
	project, err := domainplace.NewProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	if err := i18n.Use("ja"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = i18n.Use(i18n.Fallback) })
	// tools/release/switch_watcher.py recognizes this order in the live argv.
	want := []string{executable(), "turns", "sample", "-C", project.String(), "--lang", "ja"}
	if got := watcherCommand("sample", project); !slices.Equal(got, want) {
		t.Errorf("watcher argv = %q, want %q", got, want)
	}
}
