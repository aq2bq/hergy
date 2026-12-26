package staffing

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestMemberStartDecodeValidatesShortName(t *testing.T) {
	for _, input := range []struct {
		name    string
		invalid bool
	}{
		{name: "lead"},
		{name: "bad/name", invalid: true},
		{name: ""},
	} {
		t.Run(input.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "member.json")
			if err := os.WriteFile(path, []byte(`{"Short":"`+input.name+`"}`), 0o600); err != nil {
				t.Fatal(err)
			}
			body, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var start, direct MemberStart
			if err := direct.Short.UnmarshalText([]byte(input.name)); (err != nil) != input.invalid {
				t.Fatalf("decode short name directly: %v, invalid=%t", err, input.invalid)
			}
			//nolint:musttag // This checks direct JSON conversion of the internal model. Product plans use ToPlan.
			if err := json.Unmarshal(body, &start); (err != nil) != input.invalid {
				t.Fatalf("decode %q: %v, invalid=%t", input.name, err, input.invalid)
			}
			if !input.invalid && (start.Short != direct.Short || start.Short.String() != input.name) {
				t.Fatalf("short name = %q, want %q", start.Short, input.name)
			}
		})
	}
}
