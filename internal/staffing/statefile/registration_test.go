package statefile

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

func TestReadUsesOnlyTheAuthoritativeStaffingField(t *testing.T) {
	for _, raw := range []string{
		`{"backend":false,"generation":["old"],"workers":"invalid","staffing":{"backend":"rex","generation":"new","team":"demo"}}`,
		`{"backend":"other","generation":"old","workers":[{"name":"old-worker"}],"staffing":{"backend":"rex","generation":"new","team":"demo"}}`,
	} {
		l, active, err := Read([]byte(raw))
		if err != nil || !active || l.Ref() != "new" || len(l.Registration().Hires) != 0 {
			t.Fatalf("read projected instead of authoritative fields: %v %v %v", l, active, err)
		}
	}
	if _, _, err := Read([]byte(`{"backend":"rex","generation":"old","staffing":null}`)); err == nil {
		t.Fatal("a present invalid staffing field fell back to the old registration")
	}
}

func TestStaffingFactsRoundTripAcrossAnOldWriter(t *testing.T) {
	l := ImportLegacy(LegacyRegistration{Backend: "rex", Generation: "launch", Team: "demo", Workers: []Worker{{Name: "demo-worker", Time: time.Unix(123, 456)}, {Name: "unknown-worker"}}})
	worker := l.Member("demo-worker")
	newFile, err := json.Marshal(FromLaunch(l))
	if err != nil {
		t.Fatal(err)
	}
	var oldWriter LegacyRegistration
	if err := json.Unmarshal(newFile, &oldWriter); err != nil {
		t.Fatal(err)
	}
	rewritten, err := json.Marshal(oldWriter)
	if err != nil {
		t.Fatal(err)
	}
	restored, active, err := Read(rewritten)
	if err != nil || !active || restored.Member("demo-worker") != worker || worker.Launch != staffing.LaunchRef("launch") || worker.Hire == (staffing.HireRef{}) || restored.Member("unknown-worker").Hire != (staffing.HireRef{}) {
		t.Fatalf("old writer changed the worker reference: %v %v", active, err)
	}
}
