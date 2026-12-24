package statefile

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/aq2bq/hergy/internal/turntaking"
)

func TestLegacyDisplayKeepsTimelineAndActivityFacts(t *testing.T) {
	for _, tc := range []struct {
		name, payload string
		hasLine       bool
		holder, why   string
		waits         []string
	}{
		{
			name:    "old outside holder has no time",
			payload: `{"team":"fixture","holder":"human","why":"silent"}`,
			holder:  "human", why: "silent",
		},
		{
			name: "old asked holder keeps its raw reason",
			payload: `{"team":"fixture","holder":"recipient","from":"sender","why":"silent","since":"2026-01-01T00:00:00Z",` +
				`"asked":{"recipient":{"seq":41}},"opened":{"third":[{"by":"sender"},{"by":"sender"}],"recipient":[{"by":"human"},{"by":"sender"}]}}`,
			hasLine: true, holder: "recipient", why: "silent",
			waits: []string{"sender → recipient", "sender → third"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "turns.json")
			if err := os.WriteFile(path, []byte(tc.payload), 0o600); err != nil {
				t.Fatal(err)
			}
			_, view, err := Read(path)
			if err != nil {
				t.Fatal(err)
			}
			if view.Holder != tc.holder || view.Why != tc.why || !reflect.DeepEqual(view.Waits(), tc.waits) {
				t.Fatalf("saved display differs: %+v", view)
			}
			line, ok := view.Meaning()
			if ok != tc.hasLine {
				t.Fatalf("display line present = %t, want %t", ok, tc.hasLine)
			}
			if ok && (line.Kind != turntaking.AskedMemberHolding || line.Why != "" || line.From != "sender") {
				t.Fatalf("display line = %+v", line)
			}
		})
	}
}
