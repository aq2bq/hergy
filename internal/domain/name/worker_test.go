package name_test

import (
	"testing"

	"github.com/aq2bq/hergy/internal/domain/name"
)

func TestWorkerTabs(t *testing.T) {
	team, _ := name.ParseInstanceName("a-b")
	worker, _ := name.ParseWorkerName("c-d")
	label := team.WorkerTab(worker)
	if label.String() != "worker:a-b/c-d" {
		t.Fatal(label)
	}
}
