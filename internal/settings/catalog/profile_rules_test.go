package catalog

import (
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/agentmodel"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/source"
)

type testProfileRules struct{ calls int }

func (r *testProfileRules) Problems(_ agentkind.Kind, _ agentmodel.Settings, _ []string, _ map[string]string) []agentmodel.Problem {
	r.calls++
	return nil
}

func (*testProfileRules) Expand(_ agentkind.Kind, _ agentmodel.Settings, args []string, env map[string]string) ([]string, map[string]string, error) {
	return args, env, nil
}

func TestProfileRuleResultsBelongToTheCatalog(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	cat := New(t.TempDir(), t.TempDir(), projectPath(t.TempDir()), source.Disk{}, func(p string) string { return p })
	cat = cat.With(cat.ProjectProfileFile(), "version: 1\nprofiles:\n  fixture:\n    kind: claude\n    model: opus\n")
	rules := &testProfileRules{}
	configured := cat.WithProfileRules(rules)
	for range 2 {
		if _, _, err := configured.Profiles(); err != nil {
			t.Fatal(err)
		}
	}
	if rules.calls != 2 {
		t.Fatalf("rules called %d times, want 2", rules.calls)
	}
	if _, _, err := cat.Profiles(); err == nil || !strings.Contains(err.Error(), "require agent CLI rules") {
		t.Fatalf("catalog with no rules returned %v", err)
	}
}
