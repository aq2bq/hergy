package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestProductionDeadcodeLimits(t *testing.T) {
	const module = "github.com/aq2bq/hergy/"
	cases := []struct {
		name string
		pkg  string
		num  int
		want string
	}{
		{"at limit", "internal/words", 4, ""},
		{"below limit", "internal/words", 0, ""},
		{"above limit", "internal/words", 5, "internal/words: 5 (limit 4)"},
		{"unlisted package", "internal/staffing", 1, "internal/staffing: 1 (limit 0)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := json.Marshal([]any{map[string]any{
				"Path":  module + tc.pkg,
				"Funcs": make([]struct{}, tc.num),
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
