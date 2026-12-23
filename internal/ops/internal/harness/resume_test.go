package harness

import (
	"slices"
	"testing"
)

func TestResumeArgs(t *testing.T) {
	for _, tc := range []struct {
		kind string
		want []string
	}{
		{"claude", []string{"--resume", "native-id"}},
		{"codex", []string{"resume", "native-id"}},
		{"opencode", []string{"--session", "native-id"}},
		{"unknown", nil},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			var got []string
			if resume, ok := Lookup(tc.kind).Resume(); ok {
				got = resume.Args("native-id")
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("ResumeArgs = %v; want %v", got, tc.want)
			}
		})
	}
}
