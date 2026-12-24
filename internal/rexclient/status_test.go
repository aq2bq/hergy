package rexclient

import "testing"

func TestParseStatusSeparatesMissingUnknownAndError(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want Status
	}{
		{"", StatusAbsent},
		{"unknown", StatusUnknown},
		{"Working", StatusUnknown},
		{"idle ", StatusUnknown},
		{"working", StatusWorking},
		{"blocked", StatusBlocked},
		{"idle", StatusIdle},
		{"done", StatusDone},
		{"error", StatusError},
	} {
		if got := ParseStatus(tc.raw); got != tc.want {
			t.Errorf("ParseStatus(%q) = %v, want %v", tc.raw, got, tc.want)
		}
		if got := (ProgramStatus{State: tc.raw}).Status(); got != tc.want {
			t.Errorf("ProgramStatus.State %q = %v, want %v", tc.raw, got, tc.want)
		}
	}
}
