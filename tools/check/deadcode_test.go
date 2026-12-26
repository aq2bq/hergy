package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestProductionDeadcodeAllowlist(t *testing.T) {
	const module = "github.com/aq2bq/hergy/"
	words := map[string][]string{
		"internal/words": {"Labels", "Rules", "Terms", "GeneratedLocaleKey"},
	}
	cases := []struct {
		name      string
		pkg       string
		names     []string
		allowlist map[string][]string
		want      string
	}{
		{"allowed names", "internal/words", words["internal/words"], words, ""},
		{"unlisted package", "internal/staffing", []string{"Terms"}, words, "unlisted function: internal/staffing: Terms"},
		{"frozen package", "internal/staffing/statefile/internal/v017", []string{"anotherFrozenFunction"}, nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			funcs := make([]struct{ Name string }, len(tc.names))
			for i, name := range tc.names {
				funcs[i].Name = name
			}
			out, err := json.Marshal([]any{map[string]any{
				"Path":  module + tc.pkg,
				"Funcs": funcs,
			}})
			if err != nil {
				t.Fatal(err)
			}
			err = checkProductionDeadcode(string(out), tc.allowlist)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("checkProductionDeadcode = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestProductionDeadcodeRejectsInvalidReport(t *testing.T) {
	if err := checkProductionDeadcode("invalid", nil); err == nil {
		t.Fatal("invalid deadcode JSON passed")
	}
}

func TestProductionDeadcodeRejectsSameCountWithNewName(t *testing.T) {
	const report = `[{"Path":"github.com/aq2bq/hergy/internal/words","Funcs":[
		{"Name":"Labels"},{"Name":"Rules"},{"Name":"Terms"},{"Name":"unexpected"}
	]}]`
	allowlist := map[string][]string{
		"internal/words": {"Labels", "Rules", "Terms", "GeneratedLocaleKey"},
	}
	if err := checkProductionDeadcode(report, allowlist); err == nil || !strings.Contains(err.Error(), "internal/words: unexpected") {
		t.Fatalf("checkProductionDeadcode = %v, want internal/words: unexpected", err)
	}
}

func TestProductionDeadcodeRejectsStaleAllowlistName(t *testing.T) {
	const report = `[{"Path":"github.com/aq2bq/hergy/internal/words","Funcs":[{"Name":"Terms"}]}]`
	const want = "remove stale allowlist entry: internal/words: Labels"
	allowlist := map[string][]string{"internal/words": {"Terms", "Labels"}}
	if err := checkProductionDeadcode(report, allowlist); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("checkProductionDeadcode = %v, want %q", err, want)
	}
}
