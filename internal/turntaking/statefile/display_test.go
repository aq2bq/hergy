package statefile

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/turntaking"
)

func TestLegacyDisplayKeepsTimelineAndActivityFacts(t *testing.T) {
	for _, tc := range []struct {
		name, payload string
		hasLine       bool
		holder        string
		why           turntaking.OutsideReason
		waits         []string
	}{
		{
			name:    "old outside holder has no time",
			payload: `{"team":"fixture","holder":"human","why":"silent"}`,
			holder:  "human", why: turntaking.Silent,
		},
		{
			name: "old asked holder keeps its raw reason",
			payload: `{"team":"fixture","holder":"recipient","from":"sender","why":"silent","since":"2026-01-01T00:00:00Z",` +
				`"asked":{"recipient":{"seq":41}},"opened":{"third":[{"by":"sender"},{"by":"sender"}],"recipient":[{"by":"human"},{"by":"sender"}]}}`,
			hasLine: true, holder: "recipient", why: turntaking.Silent,
			waits: []string{"sender → recipient", "sender → third"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "turns.json")
			if err := os.WriteFile(path, []byte(tc.payload), 0o600); err != nil {
				t.Fatal(err)
			}
			teamInstance, old, err := ReadInstance(path)
			if err != nil || teamInstance != nil || old == nil || old.Instance != "fixture" {
				t.Fatalf("legacy import input = %v, %+v, %v", teamInstance, old, err)
			}
			view, err := ReadDisplay(path)
			if err != nil {
				t.Fatal(err)
			}
			if view == nil || view.Holder != tc.holder || view.Why != tc.why || !reflect.DeepEqual(view.Waits, tc.waits) {
				t.Fatalf("saved display differs: %+v", view)
			}
			if legacyDisplay := old.DisplayReading(); !reflect.DeepEqual(*view, legacyDisplay) {
				t.Fatalf("display and legacy import disagree: %+v, %+v", view, legacyDisplay)
			}
			if outside := view.OutsideHolding(); outside != (tc.holder == "human") {
				t.Fatalf("outside holder = %t", outside)
			}
			if tc.holder == "human" && turntaking.JudgeActivity(view, true, []turntaking.ActivityObservation{{Working: true}}, time.Time{}).State() != turntaking.WaitingTurn {
				t.Fatal("the saved outside holder must take precedence over working")
			}
			line, ok := view.Meaning()
			if ok != tc.hasLine {
				t.Fatalf("display line present = %t, want %t", ok, tc.hasLine)
			}
			if ok && (line.Holder != (turntaking.AskedMemberHolding{Name: tc.holder}) || line.From != "sender") {
				t.Fatalf("display line = %+v", line)
			}
		})
	}
}

func TestMissingFileHasNoDisplayReading(t *testing.T) {
	reading, err := ReadDisplay(filepath.Join(t.TempDir(), "turns.json"))
	if reading != nil || err != nil {
		t.Fatalf("missing turns file returned %v, %v", reading, err)
	}
	if got := turntaking.JudgeActivity(reading, true, []turntaking.ActivityObservation{{Blocked: true}, {Working: true}}, time.Time{}).State(); got != turntaking.WaitingAnswer {
		t.Fatalf("live permission wait = %v", got)
	}
	if got := turntaking.JudgeActivity(reading, true, []turntaking.ActivityObservation{{Working: true}}, time.Time{}).State(); got != turntaking.TeamWorking {
		t.Fatalf("live working status = %v", got)
	}
}

func TestLookupDistinguishesMissingStateFromHumanHolder(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "demo.json")
	if st, err := ReadDisplay(path); err != nil || st != nil {
		t.Fatalf("missing state = %+v, %v", st, err)
	}
	if err := WriteLegacy(path, &LegacyState{Instance: "demo", Holder: "human"}); err != nil {
		t.Fatal(err)
	}
	if st, err := ReadDisplay(path); err != nil || st == nil || st.Holder != "human" {
		t.Fatalf("human state = %+v, %v", st, err)
	}
}
