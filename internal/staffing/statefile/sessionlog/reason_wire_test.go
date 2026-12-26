package sessionlog

import (
	"os"
	"path/filepath"
	"testing"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
)

func TestSessionlogKeepsSavedReasons(t *testing.T) {
	teamInstance, err := domainname.ParseInstanceName("demo")
	if err != nil {
		t.Fatal(err)
	}
	prefix := `{"team":"demo","generation":"launch","project":"","phase":"started","at":"1970-01-01T00:00:00Z"`
	var covered [reasonCount]bool
	for _, tc := range []struct {
		reason Reason
		wire   string
	}{
		{NoReason, ""},
		{Missing, "missing_reference"},
		{Outdated, "outdated_integration"},
		{AgentGone, "agent_gone"},
		{AgentReadError, "agent_read_error"},
		{InvalidReference, "invalid_reference"},
		{Undelivered, "bootstrap_unreceived"},
		{StartFailed, "start_failed"},
		{unknownReason, "herdr_error"},
		{unknownReason, "future_reason"},
	} {
		covered[tc.reason] = true
		t.Run(tc.wire, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "demo.jsonl")
			row := prefix
			if tc.wire != "" {
				row += `,"reason":"` + tc.wire + `"`
			}
			row += "}\n"
			if err := os.WriteFile(path, []byte(row), 0600); err != nil {
				t.Fatal(err)
			}
			log := At(dir)
			records, err := log.Read(teamInstance)
			if err != nil || len(records) != 1 || records[0].Reason != tc.reason {
				t.Fatalf("record = %+v, err = %v", records, err)
			}
			if err := log.append(teamInstance, records[0]); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(path)
			if err != nil || string(got) != row+row {
				t.Fatalf("saved = %s, err = %v, want %s", got, err, row+row)
			}
		})
	}
	for reason, tested := range covered {
		if !tested {
			t.Errorf("no history file fixture for reason %d", reason)
		}
	}
}
