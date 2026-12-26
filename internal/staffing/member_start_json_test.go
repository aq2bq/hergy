package staffing

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
)

func TestStartKindJSONRoundTrip(t *testing.T) {
	for _, kind := range []string{"claude", "codex", "agy", "opencode", "custom-agent", ""} {
		t.Run(kind, func(t *testing.T) {
			var original MemberStart
			//nolint:musttag // This checks direct JSON conversion of the internal model. Product plans use ToPlan.
			if err := json.Unmarshal([]byte(`{"kind":"`+kind+`","Args":["--model","fixture"]}`), &original); err != nil {
				t.Fatal(err)
			}
			if original.Kind != agentkind.FromRecord(kind) {
				t.Fatalf("decoded kind = %q, want %q", original.Kind, kind)
			}
			//nolint:musttag // This checks direct JSON conversion of the internal model. Product plans use ToPlan.
			data, err := json.Marshal(original)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(data, &fields); err != nil {
				t.Fatal(err)
			}
			wantKind, err := json.Marshal(kind)
			if err != nil {
				t.Fatal(err)
			}
			if string(fields["Kind"]) != string(wantKind) {
				t.Errorf("raw MemberStart Kind = %s, want %s", fields["Kind"], wantKind)
			}
			plan, err := json.Marshal(original.ToPlan())
			if err != nil {
				t.Fatal(err)
			}
			var planKind struct {
				Kind json.RawMessage `json:"kind"`
			}
			if err := json.Unmarshal(plan, &planKind); err != nil || string(planKind.Kind) != string(wantKind) {
				t.Errorf("plan kind = %s, %v, want %s", planKind.Kind, err, wantKind)
			}
			var restored MemberStart
			//nolint:musttag // This checks direct JSON conversion of the internal model. Product plans use ToPlan.
			if err := json.Unmarshal(data, &restored); err != nil || !reflect.DeepEqual(restored, original) {
				t.Fatalf("round trip = %+v, %v, want %+v", restored, err, original)
			}
		})
	}
}
