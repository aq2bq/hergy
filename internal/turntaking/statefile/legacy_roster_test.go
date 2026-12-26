package statefile

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestForgetAbsentWhenOldStateIsLoaded(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	st := &LegacyState{
		Instance: "t", Holder: "lead", From: "human", Since: at,
		Opened:  map[string][]LegacyOpening{"old": {{By: "lead", At: at}}, "lead": {{By: "old", At: at}, {By: "human", At: at}, {By: "spec", At: at}}},
		Started: map[string]time.Time{"old": at, "lead": at},
		Told:    map[string]LegacyTell{"old": {To: "lead", At: at}, "lead": {To: "old", At: at}},
		Asked:   map[string]LegacyQuestion{"old": {Seq: 1}, "lead": {Candidates: []string{"old", "spec"}, Waiting: []string{"old", "spec"}}},
		Pending: map[string][]LegacyMessage{"old": {{From: "lead"}}, "lead": {{From: "old"}, {From: "spec", Text: "keep"}}},
		Rested:  map[string]LegacyRest{"old": {Seq: 1}}, Handed: map[string]int{"old": 1},
		Waiting: map[string]LegacyStop{"old": {Seq: 1}}, Signaled: map[string]time.Time{"old": at},
	}
	path := filepath.Join(t.TempDir(), "t.json")
	if err := WriteLegacy(path, st); err != nil {
		t.Fatal(err)
	}
	_, loaded, err := ReadInstance(path)
	if err != nil {
		t.Fatal(err)
	}
	loaded.RemoveMember("old", at.Add(time.Minute))
	want := &LegacyState{
		Instance: "t", Holder: "lead", From: "human", Since: at,
		Opened:  map[string][]LegacyOpening{"lead": {{By: "human", At: at}, {By: "spec", At: at}}},
		Started: map[string]time.Time{"lead": at}, Told: map[string]LegacyTell{},
		Asked:   map[string]LegacyQuestion{"lead": {Candidates: []string{"spec"}, Waiting: []string{"spec"}}},
		Pending: map[string][]LegacyMessage{"lead": {{From: "spec", Text: "keep"}}},
		Rested:  map[string]LegacyRest{}, Handed: map[string]int{}, Waiting: map[string]LegacyStop{}, Signaled: map[string]time.Time{},
	}
	if !reflect.DeepEqual(loaded, want) {
		t.Fatalf("retained state = %+v; want %+v", loaded, want)
	}
}

func TestForgetAbsentKeepsRosterWithoutHerdrObservation(t *testing.T) {
	for _, holder := range []string{"human", "lead", "worker"} {
		st := &LegacyState{Holder: holder, From: "lead", Since: at, Opened: map[string][]LegacyOpening{"worker": {{By: "lead", At: at}}}}
		st.RemoveMember("departed", at.Add(time.Minute))
		if st.Holder != holder || st.Since != at || len(st.Waits()) != 1 {
			t.Fatalf("roster member forgotten without a herdr observation: %+v", st)
		}
	}
}

func TestWaitsShowsRepeatedTellOnlyOnce(t *testing.T) {
	st := &LegacyState{Holder: "human"}
	st.Opened = map[string][]LegacyOpening{"dev": {{By: "lead", At: at}, {By: "spec", At: at}, {By: "lead", At: at}}}
	if got, want := st.Waits(), []string{"lead → dev", "spec → dev"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Waits() = %v, want %v", got, want)
	}
	if len(st.Opened["dev"]) != 3 {
		t.Fatal("display deduplication changed the openings")
	}
}
