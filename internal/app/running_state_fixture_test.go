package app

import (
	"testing"

	"github.com/aq2bq/hergy/internal/app/teststate"
)

func seedRunningTeam(t *testing.T, project, name, template string) {
	t.Helper()
	if err := teststate.Write(teststate.Instance{Name: name, Template: template, Project: project, WorkspaceID: "w1", WorkspaceLabel: "workspace"}); err != nil {
		t.Fatal(err)
	}
}
