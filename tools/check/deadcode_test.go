package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestProductionDeadcodeAllowlist(t *testing.T) {
	const module = "github.com/aq2bq/hergy/"
	cases := []struct {
		name  string
		pkg   string
		names []string
		want  string
	}{
		{"allowed names", "internal/words", []string{"Labels", "Rules", "Terms", "GeneratedLocaleKey"}, ""},
		{"subset", "internal/words", []string{"Labels"}, ""},
		{"unlisted package", "internal/staffing", []string{"Terms"}, "internal/staffing: Terms"},
		{"frozen package", "internal/staffing/statefile/internal/v017", []string{"anotherFrozenFunction"}, ""},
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
			err = checkProductionDeadcode(string(out))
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
	if err := checkProductionDeadcode("invalid"); err == nil {
		t.Fatal("invalid deadcode JSON passed")
	}
}

func TestProductionDeadcodeRejectsSameCountWithNewName(t *testing.T) {
	const report = `[{"Path":"github.com/aq2bq/hergy/internal/words","Funcs":[
		{"Name":"Labels"},{"Name":"Rules"},{"Name":"Terms"},{"Name":"unexpected"}
	]}]`
	if err := checkProductionDeadcode(report); err == nil || !strings.Contains(err.Error(), "internal/words: unexpected") {
		t.Fatalf("checkProductionDeadcode = %v, want internal/words: unexpected", err)
	}
}
