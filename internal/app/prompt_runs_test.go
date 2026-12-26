package app

import (
	"testing"

	"github.com/aq2bq/hergy/internal/display"
)

func TestPromptRunsOfFiltersByTemplatePlaceAndProject(t *testing.T) {
	live := display.HQRunning{Instances: []display.HQRunningInstance{{Instance: fixtureRunningTeam("core"), Template: "core", Place: "project", Project: projectPath("/p/one")},
		{Instance: fixtureRunningTeam("core-hotfix"), Template: "core", Place: "project", Project: projectPath("/p/one")},
		{Instance: fixtureRunningTeam("other"), Template: "other", Place: "project", Project: projectPath("/p/one")},
		{Instance: fixtureRunningTeam("docs"), Template: "core", Place: "global", Project: projectPath("/p/two")},
		{Instance: fixtureRunningTeam("core-elsewhere"), Template: "core", Place: "project", Project: projectPath("/p/two")},
	}}
	if got := promptRunsOf(live, projectPath("/p/one"), "core", "project"); len(got) != 2 || got[0].Instance.String() != "core" || got[1].Instance.String() != "core-hotfix" {
		t.Errorf("project runs = %+v", got)
	}
	if got := promptRunsOf(live, projectPath("/p/one"), "core", "global"); len(got) != 1 || got[0].Instance.String() != "docs" {
		t.Errorf("global runs = %+v", got)
	}
	if got := promptRunsOf(live, projectPath("/p/three"), "core", "project"); len(got) != 0 {
		t.Errorf("another project's runs = %+v", got)
	}
}
