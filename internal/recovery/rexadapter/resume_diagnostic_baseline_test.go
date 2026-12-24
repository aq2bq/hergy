package rexadapter

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
)

func TestResumeReasonUsesFirstChosenUntrustedRecord(t *testing.T) {
	for _, tc := range []struct {
		records string
		want    rexrules.Reason
	}{
		{`[{"chosen":false,"untrusted_reason":"other"},{"chosen":true,"trusted":true,"untrusted_reason":"trusted"}]`, ""},
		{`[{"chosen":true,"trusted":true},{"chosen":true,"untrusted_reason":"owner_changed"}]`, "owner_changed"},
		{`[{"chosen":true,"untrusted_reason":"Unsafe!"},{"chosen":true,"untrusted_reason":"later"}]`, "untrusted"},
	} {
		got := ResumeReason(func(method string, result any) error {
			if method != "program_resume_records" {
				t.Fatalf("unexpected read %q", method)
			}
			return json.Unmarshal([]byte(`{"records":`+tc.records+`}`), result)
		})
		if got != tc.want {
			t.Errorf("%s: reason = %q, want %q", tc.records, got, tc.want)
		}
	}
	if got := ResumeReason(func(string, any) error { return errors.New("unreadable") }); got != "" {
		t.Errorf("unreadable resume history: reason = %q", got)
	}
}

func TestResumeStatusWarningPrecedence(t *testing.T) {
	mismatch := rexrules.Mismatch{Reason: rexrules.FlagNotListed, Flags: []string{"--resume"}}
	for _, tc := range []struct {
		name                string
		file                rexrules.Mismatch
		incomplete, managed bool
		installed           rexrules.InstallState
		want                rexrules.Reason
		wantFlags           []string
	}{
		{"incomplete", mismatch, true, true, rexrules.Missing, "config_incomplete", nil},
		{"uncertain", rexrules.Mismatch{Reason: mismatch.Reason, Flags: mismatch.Flags, Uncertain: true}, false, true, rexrules.Missing, "server_reason", nil},
		{"no file mismatch", rexrules.Mismatch{}, false, true, rexrules.Missing, "server_reason", nil},
		{"managed file missing", mismatch, false, true, rexrules.Missing, "rules_missing", mismatch.Flags},
		{"managed file broken", mismatch, false, true, rexrules.Broken, "rules_broken", mismatch.Flags},
		{"managed file outdated", mismatch, false, true, rexrules.Outdated, "rules_outdated", mismatch.Flags},
		{"managed file unloaded", mismatch, false, true, rexrules.Unloaded, "rules_unloaded", mismatch.Flags},
		{"installation unusable but mismatch unrelated", rexrules.Mismatch{Reason: rexrules.WrongDir}, false, true, rexrules.Missing, rexrules.WrongDir, nil},
		{"managed file installed", mismatch, false, true, rexrules.Installed, mismatch.Reason, mismatch.Flags},
		{"user configuration", mismatch, false, false, rexrules.Missing, mismatch.Reason, mismatch.Flags},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status := ResumeStatus{File: tc.file, Managed: tc.managed, Server: "server_reason"}
			reason, flags := status.Warning(tc.incomplete, tc.installed)
			if reason != tc.want || !slices.Equal(flags, tc.wantFlags) {
				t.Fatalf("warning = %q %v, want %q %v", reason, flags, tc.want, tc.wantFlags)
			}
		})
	}
}
