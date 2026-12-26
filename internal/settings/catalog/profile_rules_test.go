package catalog

import (
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentmodel"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/source"
)

type testProfileRules struct {
	calls    int
	problems []agentmodel.Problem
}

func (r *testProfileRules) Problems(_ string, _ agentmodel.Settings, _ []string, _ map[string]string) []agentmodel.Problem {
	r.calls++
	return r.problems
}

func (*testProfileRules) Expand(_ string, _ agentmodel.Settings, args []string, env map[string]string) ([]string, map[string]string, error) {
	return args, env, nil
}

func TestProfileRuleResultsBelongToTheCatalog(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	text := "version: 1\nprofiles:\n  fixture:\n    kind: claude\n    model: opus\n"
	catalogWith := func(rules *testProfileRules) *Catalog {
		t.Helper()
		cat := New(rules, t.TempDir(), t.TempDir(), projectPath(t.TempDir()), source.Disk{}, func(p string) string { return p })
		return cat.With(cat.ProjectProfileFile(), text)
	}
	rules := &testProfileRules{}
	configured := catalogWith(rules)
	for range 2 {
		if _, _, err := configured.Profiles(); err != nil {
			t.Fatal(err)
		}
	}
	if rules.calls != 2 {
		t.Fatalf("rules called %d times, want 2", rules.calls)
	}
	rejects := &testProfileRules{problems: []agentmodel.Problem{{Field: "model", Key: "profile.model-invalid", Args: []any{"model"}}}}
	if _, _, err := catalogWith(rejects).Profiles(); err == nil || !strings.Contains(err.Error(), "profiles.fixture.model") {
		t.Fatalf("catalog with rejecting rules returned %v", err)
	}
	if rejects.calls != 1 || rules.calls != 2 {
		t.Fatalf("catalogs shared rules: accepting calls = %d, rejecting calls = %d", rules.calls, rejects.calls)
	}
}
